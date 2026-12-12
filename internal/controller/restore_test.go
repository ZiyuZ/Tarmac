package controller

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func TestRestoreOnEnqueue(t *testing.T) {
	for _, tc := range []struct {
		name, path         string
		body               any
		wantCode, wantJobs int
	}{
		{"retry", "/api/jobs/old/retry", nil, 200, 1},
		{"append", "/api/jobs", map[string]any{"batch_id": "b", "name": "new", "command": []string{"true"}}, 201, 2},
		{"submit", "/api/batches/submit", map[string]any{
			"batch_id": "b",
			"jobs":     []map[string]any{{"name": "new", "command": []string{"true"}}},
		}, 201, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// No scheduler here. Observe only events emitted by these requests.
			ctx := t.Context()
			st, err := store.Open(filepath.Join(t.TempDir(), "restore.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			c := New(Config{}, st, nil, nil, nil)
			server := httptest.NewServer(c.Handler())
			defer server.Close()
			batch := &model.Batch{ID: "b", Archived: true, OnFailure: model.OnFailureStopBatch, SummaryCursorAt: 15}
			if err := st.CreateBatch(ctx, batch); err != nil {
				t.Fatal(err)
			}
			job := &model.Job{
				ID: "old", Name: "old", BatchID: "b", Command: []string{"true"},
				Status: model.JobStatusFailed, Attempt: 1, ExecutionID: "attempt1", FinishedAt: 15,
			}
			if err := st.CreateJob(ctx, job); err != nil {
				t.Fatal(err)
			}
			check := func(archived bool, count int) {
				t.Helper()
				b, err := st.GetBatch(ctx, "b")
				if err != nil || b.Archived != archived || b.SummaryCursorAt != 15 || b.OnFailure != model.OnFailureStopBatch {
					t.Fatalf("batch: %+v, %v", b, err)
				}
				jobs, err := st.ListJobs(ctx, store.JobFilter{BatchID: "b"})
				if err != nil || len(jobs) != count {
					t.Fatalf("jobs: %+v, %v", jobs, err)
				}
				if archived && (jobs[0].Status != model.JobStatusFailed || jobs[0].ExecutionID != "attempt1") {
					t.Fatalf("failed enqueue changed original job: %+v", jobs[0])
				}
			}
			post := func(want int) {
				t.Helper()
				if code, data := doJSONReq(t, "POST", server.URL+tc.path, tc.body); code != want {
					t.Fatalf("expected %d, got %d %s", want, code, data)
				}
			}

			// Fail after the job row has been inserted/reset but before commit.
			events, unsubscribe := c.events.Subscribe()
			defer unsubscribe()
			if _, err := st.DB().ExecContext(ctx, `CREATE TRIGGER reject_restore AFTER UPDATE OF archived ON batches
				WHEN NEW.archived = 0 BEGIN SELECT RAISE(ABORT, 'cannot restore'); END`); err != nil {
				t.Fatal(err)
			}
			post(http.StatusInternalServerError)
			check(true, 1)
			select {
			case event := <-events:
				t.Fatalf("rolled-back change emitted %s", event.Type)
			default:
			}
			if _, err := st.DB().ExecContext(ctx, "DROP TRIGGER reject_restore"); err != nil {
				t.Fatal(err)
			}

			// The UI uses this stream to unhide the batch, then refresh its job.
			client := &http.Client{Timeout: 3 * time.Second}
			response, err := client.Get(server.URL + "/api/events")
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			sc := bufio.NewScanner(response.Body)
			readEvent := func(kind string, data any) {
				t.Helper()
				if !sc.Scan() || sc.Text() != "event: "+kind {
					t.Fatalf("bad %s event at %q: %v", kind, sc.Text(), sc.Err())
				}
				if !sc.Scan() || json.Unmarshal([]byte(strings.TrimPrefix(sc.Text(), "data: ")), data) != nil {
					t.Fatalf("bad %s payload: %s", kind, sc.Text())
				}
				if !sc.Scan() || sc.Text() != "" {
					t.Fatalf("missing separator after %s", kind)
				}
			}
			post(tc.wantCode)
			check(false, tc.wantJobs)
			var restored model.Batch
			readEvent("batch_updated", &restored)
			if restored.Archived || restored.ID != "b" || restored.OnFailure != model.OnFailureStopBatch || restored.SummaryCursorAt != 15 {
				t.Fatalf("stale batch: %+v", restored)
			}
			var queued model.Job
			readEvent("job_updated", &queued)
			if queued.BatchID != "b" || queued.Status != model.JobStatusQueued || queued.ExecutionID != "" || queued.FinishedAt != 0 {
				t.Fatalf("unexpected job: %+v", queued)
			}
			post(http.StatusConflict)
			check(false, tc.wantJobs)
		})
	}
}

func TestRejectedRetryDoesNotRestoreBatch(t *testing.T) {
	env := setupTestController(t)
	ctx := t.Context()
	// An active job may have been appended before restoration was atomic.
	if err := env.store.CreateBatch(ctx, &model.Batch{ID: "b", Archived: true}); err != nil {
		t.Fatal(err)
	}
	if err := env.store.CreateJob(ctx, &model.Job{
		ID: "j", Name: "running", Command: []string{"true"}, BatchID: "b", Status: model.JobStatusRunning,
	}); err != nil {
		t.Fatal(err)
	}
	if code, data := doJSONReq(t, "POST", env.baseURL+"/api/jobs/j/retry", nil); code != http.StatusConflict {
		t.Fatalf("retry rejected with wrong response: %d %s", code, data)
	}
	if b, err := env.store.GetBatch(ctx, "b"); err != nil || !b.Archived {
		t.Fatalf("invalid retry changed batch: %+v %v", b, err)
	}
}
