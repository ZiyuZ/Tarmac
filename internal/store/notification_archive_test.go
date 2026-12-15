package store

import (
	"path/filepath"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// Older fixtures start from a fresh schema and remove objects added later.
const dropNotificationArchive = dropJobAttempts + `DROP INDEX idx_notification_logs_archive;
ALTER TABLE notification_logs DROP COLUMN archived;
`

func TestNotificationArchiveUpgradePreservesReceipts(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "v3.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateBatch(ctx, &model.Batch{ID: "b"}); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateJob(ctx, &model.Job{ID: "j", BatchID: "b", Name: "sample", Command: []string{"true"}, Status: model.JobStatusSucceeded, Attempt: 1, ExecutionID: "first"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(dropNotificationArchive + `PRAGMA user_version=3;`); err != nil {
		t.Fatal(err)
	}
	receipt := model.NotificationLog{BatchID: "b", NotifierName: "target", EventType: "batch_summary", Status: "sent", Payload: `{"jobs":[{"id":"j","attempt":1,"execution_id":"first","status":"succeeded"}]}`}
	if err := s.InsertNotificationLog(ctx, &receipt); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	for _, archived := range []bool{false, true, false} {
		s, err = Open(path)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := s.ListNotificationLogs(ctx, NotificationFilter{Archived: &archived})
		receipt.Archived = archived
		if err != nil || len(rows) != 1 || *rows[0] != receipt {
			t.Fatalf("receipt changed or missing (archived=%v): %+v, %v", archived, rows, err)
		}
		unreported, err := s.UnreportedJobs(ctx, "b")
		if err != nil || len(unreported) != 0 {
			t.Fatalf("receipt missing from deduplication: %v, %v", unreported, err)
		}
		if changed, err := s.SetNotificationsArchived(ctx, []int64{receipt.ID}, !archived); err != nil || changed != 1 {
			t.Fatalf("archive: changed=%d error=%v", changed, err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
