package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func seedArchiveBatch(t *testing.T, st *store.Store, id string, jobs ...model.Job) {
	t.Helper()
	created := time.Now().Add(-10 * 24 * time.Hour).Unix()
	if err := st.CreateBatch(t.Context(), &model.Batch{ID: id, CreatedAt: created, UpdatedAt: created}); err != nil {
		t.Fatal(err)
	}
	for i, j := range jobs {
		j.ID = fmt.Sprintf("%s-%d", id, i)
		j.Name, j.BatchID, j.CreatedAt, j.Command = j.ID, id, created, []string{"true"}
		if err := st.CreateJob(t.Context(), &j); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAutoArchiveSettingsAndRestore(t *testing.T) {
	env := setupTestController(t)
	ctx := t.Context()
	url := env.baseURL + "/api/settings"
	check := func(want int) {
		t.Helper()
		code, data := doJSONReq(t, "GET", url, nil)
		var got struct {
			Hours *int `json:"auto_archive_hours"`
		}
		if code != 200 || json.Unmarshal(data, &got) != nil || got.Hours == nil || *got.Hours != want || loadSettings(env.store).AutoArchiveHours != want {
			t.Fatalf("want auto_archive_hours=%d, got %d %s", want, code, data)
		}
	}
	set := func(hours, wantCode int) {
		t.Helper()
		code, data := doJSONReq(t, "PUT", url, map[string]int{"auto_archive_hours": hours})
		if code != wantCode {
			t.Fatalf("set %d: got %d %s", hours, code, data)
		}
	}
	archived := func(want bool) {
		t.Helper()
		batch, err := env.store.GetBatch(ctx, "done")
		if err != nil || batch.Archived != want {
			t.Fatalf("want archived=%t, got %+v, %v", want, batch, err)
		}
	}
	finish := time.Now().Add(-96 * time.Hour).Unix()
	seedArchiveBatch(t, env.store, "done", model.Job{Status: model.JobStatusSucceeded, FinishedAt: finish})
	check(0)
	archived(false)
	set(168, 200)
	for _, bad := range []int{-1, 1, 48, 169} {
		set(bad, http.StatusBadRequest)
	}
	check(168)
	archived(false)
	events, unsubscribe := env.ctrl.events.Subscribe()
	defer unsubscribe()
	set(72, 200)
	check(72)
	archived(true)
	select {
	case ev := <-events:
		if ev.Type != "batches_archived" || string(ev.Data) != `["done"]` {
			t.Fatalf("unexpected event: %+v", ev)
		}
	default:
		t.Fatal("setting change did not publish the archive")
	}

	code, data := doJSONReq(t, "POST", env.baseURL+"/api/batches/done/unarchive", nil)
	if code != 200 {
		t.Fatalf("restore: %d %s", code, data)
	}
	set(24, 200)
	check(24)
	archived(false)
	// The grace period follows the restored batch across settings changes.
	set(0, 200)
	check(0)
	set(24, 200)
	archived(false)
	code, data = doJSONReq(t, "POST", env.baseURL+"/api/batches/archive-completed", map[string]bool{"all": true})
	if code != 200 {
		t.Fatalf("manual archive: %d %s", code, data)
	}
	archived(true)
}

func TestAutoArchiveStartupAndMinuteChecks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		st, err := store.Open(filepath.Join(t.TempDir(), "archive.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		defer cancel()
		if err := st.SetSettings(ctx, map[string]string{"auto_archive_hours": "24"}); err != nil {
			t.Fatal(err)
		}
		c := New(Config{}, st, nil, nil, nil)
		events, unsubscribe := c.events.Subscribe()
		defer unsubscribe()

		cutoff := time.Now().Add(-24 * time.Hour).Unix()
		old := model.Job{Status: model.JobStatusSucceeded, FinishedAt: cutoff - 1}
		seedArchiveBatch(t, st, "empty")
		seedArchiveBatch(t, st, "all-terminal", old,
			model.Job{Status: model.JobStatusCancelled, FinishedAt: cutoff},
			model.Job{Status: model.JobStatusFailed, FinishedAt: cutoff},
			model.Job{Status: model.JobStatusBlocked, FinishedAt: cutoff})
		seedArchiveBatch(t, st, "missing-old", model.Job{Status: model.JobStatusFailed, UpdatedAt: cutoff})
		seedArchiveBatch(t, st, "missing-recent", model.Job{Status: model.JobStatusBlocked})
		seedArchiveBatch(t, st, "finishes-last", old, model.Job{Status: model.JobStatusSucceeded, FinishedAt: cutoff + 1})
		for _, status := range []model.JobStatus{model.JobStatusQueued, model.JobStatusSyncing, model.JobStatusRunning, model.JobStatusCollecting} {
			seedArchiveBatch(t, st, string(status), old, model.Job{Status: status, UpdatedAt: cutoff})
		}

		check := func(want ...string) {
			t.Helper()
			synctest.Wait()
			var ids []string
			select {
			case event := <-events:
				if event.Type != "batches_archived" || json.Unmarshal(event.Data, &ids) != nil || len(ids) == 0 {
					t.Fatalf("unexpected event: %+v", event)
				}
			default:
			}
			slices.Sort(ids)
			if !slices.Equal(ids, want) {
				t.Fatalf("unexpected archived batches: %v, want %v", ids, want)
			}
		}
		stop := c.startAutoArchive(ctx)
		check("all-terminal", "missing-old")
		time.Sleep(59 * time.Second)
		check()
		time.Sleep(time.Second)
		check("finishes-last")
		time.Sleep(time.Minute)
		check()
		archived := true
		batches, err := st.ListBatches(ctx, &archived)
		if err != nil || len(batches) != 3 {
			t.Fatalf("unexpected archived batches: %+v, %v", batches, err)
		}
		stop()

		// Restart just before the restored batch reaches the cutoff. Only
		// the job with a missing finish time should be eligible at startup.
		batch, err := st.GetBatch(ctx, "all-terminal")
		if err != nil {
			t.Fatal(err)
		}
		batch.Archived = false
		if err := st.UpdateBatch(ctx, batch); err != nil {
			t.Fatal(err)
		}
		time.Sleep(24*time.Hour - time.Minute)
		stop = c.startAutoArchive(ctx)
		defer stop()
		check("missing-recent")
		time.Sleep(time.Minute)
		check("all-terminal")
	})
}
