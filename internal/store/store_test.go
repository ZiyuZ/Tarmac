package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "tarmac.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestSchemaFreshV20MigrationAndOldRejection(t *testing.T) {
	ctx := context.Background()

	// 1. Fresh DB opens at currentSchemaVersion.
	st := openTestStore(t)
	var ver int
	if err := st.db.QueryRow("PRAGMA user_version").Scan(&ver); err != nil || ver != currentSchemaVersion {
		t.Fatalf("fresh version=%d err=%v", ver, err)
	}

	// 2. Old schema version (< v19) is rejected.
	oldPath := filepath.Join(t.TempDir(), "old.db")
	raw, err := sql.Open("sqlite", oldPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("CREATE TABLE dummy(id TEXT); PRAGMA user_version = 15;"); err != nil {
		t.Fatal(err)
	}
	_ = raw.Close()
	if _, err := Open(oldPath); err == nil {
		t.Fatal("expected old schema v15 to be rejected")
	}

	// 3. One-shot v20 -> v21 migration upgrades cleanly and preserves rows.
	v20Path := filepath.Join(t.TempDir(), "v20.db")
	raw, err = sql.Open("sqlite", v20Path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = raw.Exec(`
		CREATE TABLE nodes (id TEXT PRIMARY KEY, kind TEXT NOT NULL, auth_mode TEXT NOT NULL DEFAULT 'key', password_enc TEXT NOT NULL DEFAULT '');
		CREATE TABLE batches (id TEXT PRIMARY KEY, project_dir TEXT NOT NULL DEFAULT '', on_failure TEXT NOT NULL DEFAULT 'continue', notify_on TEXT NOT NULL DEFAULT 'smart', notifier_ref TEXT NOT NULL DEFAULT '', notify_debounce_sec INTEGER NOT NULL DEFAULT 30, summary_cursor_at INTEGER NOT NULL DEFAULT 0, archived INTEGER NOT NULL DEFAULT 0, archived_at INTEGER NOT NULL DEFAULT 0, archive_token TEXT NOT NULL DEFAULT '', purge_pending INTEGER NOT NULL DEFAULT 0, purge_error TEXT NOT NULL DEFAULT '', ttl_sec INTEGER NOT NULL DEFAULT 0, expires_at INTEGER NOT NULL DEFAULT 0, paused INTEGER NOT NULL DEFAULT 0, priority INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL);
		CREATE TABLE jobs (id TEXT PRIMARY KEY, batch_id TEXT NOT NULL, name TEXT NOT NULL, command_json TEXT NOT NULL, storage_id TEXT NOT NULL DEFAULT '', git_diff TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL);
		CREATE TABLE job_attempts (job_id TEXT NOT NULL, attempt INTEGER NOT NULL, execution_id TEXT NOT NULL DEFAULT '', storage_id TEXT NOT NULL DEFAULT '', PRIMARY KEY (job_id, attempt));
		CREATE TABLE notification_logs (id INTEGER PRIMARY KEY AUTOINCREMENT, batch_id TEXT NOT NULL DEFAULT '', job_id TEXT NOT NULL DEFAULT '', notifier_name TEXT NOT NULL DEFAULT '', event_type TEXT NOT NULL, status TEXT NOT NULL, payload TEXT NOT NULL DEFAULT '', error TEXT NOT NULL DEFAULT '', archived INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
		CREATE TABLE external_resources (node_id TEXT NOT NULL, project TEXT NOT NULL, name TEXT NOT NULL, path TEXT NOT NULL, token TEXT NOT NULL, PRIMARY KEY (node_id, project, name));
		CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at INTEGER NOT NULL);
		INSERT INTO settings (key, value, updated_at) VALUES ('ui', '{}', 100);
		INSERT INTO batches (id, created_at, updated_at) VALUES ('b-v20', 100, 100);
		INSERT INTO external_resources (node_id, project, name, path, token) VALUES ('n1', 'proj', 'ds', '/data/ds', 'old-tok');
		PRAGMA user_version = 20;
	`)
	if err != nil {
		t.Fatal(err)
	}
	_ = raw.Close()

	upgraded, err := Open(v20Path)
	if err != nil {
		t.Fatalf("v20->v21 Open: %v", err)
	}
	defer upgraded.Close()

	b, err := upgraded.GetBatch(ctx, "b-v20")
	if err != nil || b.ID != "b-v20" {
		t.Fatalf("migrated batch: %+v err=%v", b, err)
	}
	refs, err := upgraded.ListExternalResources(ctx, "n1", nil)
	if err != nil || len(refs) != 1 || refs[0].Path != "/data/ds" {
		t.Fatalf("migrated external resources: %+v err=%v", refs, err)
	}
	if err := upgraded.SaveExternalResource(ctx, "n1", refs[0]); err != nil {
		t.Fatal(err)
	}
}

func TestNodesBatchesJobsAndRevisions(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	n1 := &model.Node{ID: "gpu-1", Kind: model.NodeKindSSH, SSHHost: "h1", Enabled: true, IsDefault: true}
	n2 := &model.Node{ID: "gpu-2", Kind: model.NodeKindLocal, Enabled: true}
	if err := st.CreateNode(ctx, n1); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateNode(ctx, n2); err != nil {
		t.Fatal(err)
	}
	if err := st.SetDefaultNode(ctx, "gpu-2"); err != nil {
		t.Fatal(err)
	}
	got1, _ := st.GetNode(ctx, "gpu-1")
	got2, _ := st.GetNode(ctx, "gpu-2")
	if got1.IsDefault || !got2.IsDefault {
		t.Fatalf("default switch failed: n1=%v n2=%v", got1.IsDefault, got2.IsDefault)
	}

	if err := st.CreateBatch(ctx, &model.Batch{ID: "b1", NotifyOn: model.NotifySmart, OnFailure: model.OnFailureContinue}); err != nil {
		t.Fatal(err)
	}
	j := &model.Job{
		ID: "j1", BatchID: "b1", Name: "train", Command: []string{"python", "train.py"},
		Status: model.JobStatusQueued, GPUs: 1, Priority: 5,
	}
	if err := st.CreateJob(ctx, j); err != nil {
		t.Fatal(err)
	}

	// Atomic EditJob updates command and priority, bumps ConfigRevision, and records revision history.
	newPrio := 20
	newCmd := []string{"python", "train.py", "--lr=1e-4"}
	edited, err := st.EditJob(ctx, "j1", JobEdit{
		Command:  newCmd,
		Priority: &newPrio,
	})
	if err != nil {
		t.Fatalf("EditJob: %v", err)
	}
	if edited.ConfigRevision != 2 || edited.Priority != 20 || len(edited.Command) != 3 {
		t.Fatalf("unexpected edited job: %+v", edited)
	}
	revs, err := st.ListJobRevisions(ctx, "j1")
	if err != nil || len(revs) != 2 {
		t.Fatalf("expected 2 revisions, got %+v err=%v", revs, err)
	}
}

func TestMetricReplayDeduplicationAndAttempts(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	_ = st.CreateBatch(ctx, &model.Batch{ID: "b"})
	job := &model.Job{
		ID: "j", BatchID: "b", Name: "train", Command: []string{"train"},
		ExecutionID: "exec-1", Attempt: 1, Status: model.JobStatusFailed, AssignedNode: "n1", StartedAt: 100,
	}
	_ = st.CreateJob(ctx, job)
	// Transition to attempt 2 records attempt 1 automatically via UpdateJob.
	job.Attempt = 2
	job.ExecutionID = "exec-2"
	job.Status = model.JobStatusRunning
	if err := st.UpdateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	attempts, err := st.ListJobAttempts(ctx, "j")
	if err != nil || len(attempts) < 1 || attempts[0].ExecutionID != "exec-1" {
		t.Fatalf("attempts: %+v err=%v", attempts, err)
	}

	step := 1.0
	for _, m := range []*model.JobMetric{
		{JobID: "j", ExecutionID: "exec-1", ReportIndex: 1, Step: &step, Metrics: map[string]float64{"loss": 0.9}},
		{JobID: "j", ExecutionID: "exec-2", ReportIndex: 1, Step: &step, Metrics: map[string]float64{"loss": 0.4}},
		{JobID: "j", ExecutionID: "exec-2", ReportIndex: 1, Step: &step, Metrics: map[string]float64{"loss": 0.4}}, // duplicate replay
		{JobID: "j", ExecutionID: "exec-2", ReportIndex: 2, Step: &step, Metrics: map[string]float64{"loss": 0.2}},
	} {
		if err := st.InsertJobMetric(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	current, err := st.ListCurrentJobReports(ctx, "j", 0, false)
	if err != nil || len(current) != 2 || current[1].ReportIndex != 2 {
		t.Fatalf("current reports: %+v err=%v", current, err)
	}
	all, err := st.ListJobMetrics(ctx, "j", 0)
	if err != nil || len(all) != 3 {
		t.Fatalf("all metrics: len=%d err=%v", len(all), err)
	}
}

func TestExternalResourcesPurgeAndNotificationReceipts(t *testing.T) {
	st := openTestStore(t)
	ctx := context.Background()

	// External resources upsert & unlink.
	if err := st.CreateNode(ctx, &model.Node{ID: "n1", Kind: model.NodeKindLocal, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveExternalResource(ctx, "n1", model.ExternalResource{Project: "p", Name: "ds", Path: "/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveExternalResource(ctx, "n1", model.ExternalResource{Project: "p", Name: "ds", Path: "/v2"}); err != nil {
		t.Fatal(err)
	}
	refs, err := st.ListExternalResources(ctx, "n1", nil)
	if err != nil || len(refs) != 1 || refs[0].Path != "/v2" {
		t.Fatalf("refs after upsert: %+v err=%v", refs, err)
	}
	if err := st.UnlinkExternalResource(ctx, "n1", model.ExternalResource{Project: "p", Name: "ds"}); err != nil {
		t.Fatal(err)
	}
	if refs, _ = st.ListExternalResources(ctx, "n1", nil); len(refs) != 0 {
		t.Fatalf("expected 0 refs after unlink, got %+v", refs)
	}

	// Notification receipts & retry queries.
	batch := &model.Batch{ID: "b-notif", NotifierRef: "hook", TTLSec: 60}
	if err := st.CreateBatch(ctx, batch); err != nil {
		t.Fatal(err)
	}
	_ = st.CreateJob(ctx, &model.Job{ID: "j-a", BatchID: "b-notif", Name: "a", Command: []string{"true"}, Status: model.JobStatusSucceeded, Attempt: 1, ExecutionID: "e-a"})
	_ = st.CreateJob(ctx, &model.Job{ID: "j-b", BatchID: "b-notif", Name: "b", Command: []string{"true"}, Status: model.JobStatusFailed, Attempt: 1, ExecutionID: "e-b"})

	unreported, err := st.UnreportedJobs(ctx, "b-notif")
	if err != nil || len(unreported) != 2 {
		t.Fatalf("expected 2 unreported jobs, got %d err=%v", len(unreported), err)
	}
	entry := &model.NotificationLog{
		BatchID: "b-notif", NotifierName: "hook", EventType: "failure_batch",
		Status: "pending", Payload: `{}`, Attempts: 1, NextRetryAt: 50,
	}
	if err := st.InsertNotificationLog(ctx, entry, model.NotifySmart, NotificationReceipt{
		JobID: "j-b", Attempt: 1, ExecutionID: "e-b", Status: model.JobStatusFailed,
	}); err != nil {
		t.Fatal(err)
	}
	unreported, _ = st.UnreportedJobs(ctx, "b-notif")
	if len(unreported) != 1 || unreported[0].ID != "j-a" {
		t.Fatalf("expected only j-a unreported, got %+v", unreported)
	}
	due, err := st.NextDueNotification(ctx, 100)
	if err != nil || due == nil || due.ID != entry.ID {
		t.Fatalf("due notifications: %+v err=%v", due, err)
	}

	if err := st.ClaimPurge(ctx, batch, true); err == nil {
		t.Fatal("expected automatic purge on unarchived batch to fail")
	}
	if archived, err := st.ArchiveCompletedBatches(ctx, []string{"b-notif"}, nil); err != nil || len(archived) != 1 {
		t.Fatalf("ArchiveCompletedBatches: %v %v", archived, err)
	}
	candidate, err := st.PurgeCandidate(ctx, batch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ClaimPurge(ctx, candidate, true); err == nil {
		t.Fatal("automatic purge discarded a pending notification")
	}
	if err := st.UpdateNotificationDelivery(ctx, entry.ID, "sent", 2, 0, ""); err != nil {
		t.Fatal(err)
	}
	edit := BatchEdit{Expected: &BatchFields{TTLSec: &candidate.TTLSec}, BatchFields: BatchFields{TTLSec: new(int64)}}
	kept, _, err := st.EditBatch(ctx, batch.ID, edit)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.EditBatch(ctx, batch.ID, edit); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("stale batch edit: %v", err)
	}
	if err := st.ClaimPurge(ctx, candidate, true); err == nil {
		t.Fatal("stale automatic purge ignored cleared retention")
	}
	if err := st.ClaimPurge(ctx, kept, false); err != nil {
		t.Fatalf("ClaimPurge: %v", err)
	}
	if err := st.FinishPurge(ctx, "b-notif"); err != nil {
		t.Fatalf("FinishPurge: %v", err)
	}
	if _, err := st.GetBatch(ctx, "b-notif"); err == nil {
		t.Fatal("expected batch deleted")
	}
}
