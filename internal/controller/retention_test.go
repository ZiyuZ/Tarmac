package controller

import (
	"errors"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func TestTemporaryBatchLifecycle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		root := t.TempDir()
		st, err := store.Open(filepath.Join(root, "test.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		c := New(Config{DataDir: root}, st, nil, nil, nil)
		defer c.notify.Close()
		seed := func(id string, states ...model.JobStatus) {
			t.Helper()
			if err := st.CreateBatch(ctx, &model.Batch{ID: id, TTLSec: 3600}); err != nil {
				t.Fatal(err)
			}
			for i, status := range states {
				name := id + string(rune('a'+i))
				j := &model.Job{ID: name, BatchID: id, Name: name, Command: []string{"true"}, Status: status}
				if status.IsTerminal() {
					j.FinishedAt = model.NowUnix()
				}
				if err := st.CreateJob(ctx, j); err != nil {
					t.Fatal(err)
				}
			}
		}
		check := func(id string, archived bool, expiry int64) *model.Batch {
			t.Helper()
			b, err := st.GetBatch(ctx, id)
			if err != nil || b.Archived != archived || b.ExpiresAt != expiry {
				t.Fatalf("%s: %+v err=%v", id, b, err)
			}
			return b
		}
		seed("quick", model.JobStatusSucceeded, model.JobStatusQueued)
		seed("failed", model.JobStatusSucceeded, model.JobStatusFailed)
		seed("blocked", model.JobStatusBlocked)
		seed("cancelled", model.JobStatusCancelled)
		seed("restored", model.JobStatusSucceeded)
		seed("pending", model.JobStatusSucceeded)
		seed("kept", model.JobStatusSucceeded)
		seedArchiveBatch(t, st, "normal", model.Job{Status: model.JobStatusSucceeded})
		deadline := model.NowUnix() + 3600
		time.Sleep(20 * time.Minute)
		stop := c.startRetentionLoop(ctx)
		synctest.Wait()
		stop()
		check("quick", false, 0)
		check("normal", false, 0)
		check("cancelled", true, deadline)
		check("failed", false, 0)
		check("blocked", false, 0)
		if b, err := st.RestoreBatch(ctx, "restored"); err != nil || b.TTLSec != 0 || b.ExpiresAt != 0 {
			t.Fatal(b, err)
		}
		old := check("kept", true, deadline)
		zero := int64(0)
		if b, _, err := st.EditBatch(ctx, "kept", store.BatchEdit{BatchFields: store.BatchFields{TTLSec: &zero}}); err != nil || b.TTLSec != 0 || b.ExpiresAt != 0 {
			t.Fatal(b, err)
		}
		if err := st.ClaimAutomaticPurge(ctx, "kept", old.ArchiveToken); !errors.Is(err, model.ErrConflict) {
			t.Fatal("stale deadline claimed", err)
		}
		j, err := st.GetJob(ctx, "quickb")
		if err != nil {
			t.Fatal(err)
		}
		j.Status = model.JobStatusSucceeded
		j.FinishedAt = model.NowUnix()
		if err := st.UpdateJob(ctx, j); err != nil {
			t.Fatal(err)
		}
		c.handleJobTerminal(ctx, j)
		check("quick", true, deadline+1200)
		receipt := &model.NotificationLog{BatchID: "pending", EventType: "batch_summary", Status: "pending"}
		if err := st.InsertNotificationLog(ctx, receipt); err != nil {
			t.Fatal(err)
		}
		time.Sleep(40*time.Minute - time.Second)
		c.resumePurges(ctx)
		check("cancelled", true, deadline)
		time.Sleep(time.Second)
		c.resumePurges(ctx)
		if _, err := st.GetBatch(ctx, "cancelled"); !errors.Is(err, model.ErrNotFound) {
			t.Fatal("expired batch retained", err)
		}
		check("pending", true, deadline)
		check("kept", true, 0)
		check("quick", true, deadline+1200)
		if err := st.FinishNotifications(ctx, []int64{receipt.ID}, "sent", ""); err != nil {
			t.Fatal(err)
		}
		c.resumePurges(ctx)
		if _, err := st.GetBatch(ctx, "pending"); !errors.Is(err, model.ErrNotFound) {
			t.Fatal(err)
		}
		retried, b, err := st.RetryJob(ctx, j.ID)
		if err != nil || b.Archived || b.TTLSec != 3600 || b.ExpiresAt != 0 {
			t.Fatal(b, err)
		}
		time.Sleep(2 * time.Hour)
		c.archiveEphemeral(ctx, nil)
		c.resumePurges(ctx)
		check("quick", false, 0)
		retried.Status = model.JobStatusSucceeded
		retried.FinishedAt = model.NowUnix()
		if err := st.UpdateJob(ctx, retried); err != nil {
			t.Fatal(err)
		}
		c.handleJobTerminal(ctx, retried)
		check("quick", true, model.NowUnix()+3600)
		time.Sleep(30 * 24 * time.Hour)
		c.autoArchive(ctx, 24)
		check("failed", false, 0)
		check("blocked", false, 0)
		if _, err := st.ArchiveCompletedBatches(ctx, []string{"failed"}, nil); err != nil {
			t.Fatal(err)
		}
		c.settings.AutoPurgeDays = 7
		time.Sleep(8 * 24 * time.Hour)
		c.resumePurges(ctx)
		check("failed", true, 0)
	})
}
