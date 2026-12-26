package store

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

const dropStorageSnapshots = `ALTER TABLE jobs DROP COLUMN failure_kind; ALTER TABLE job_attempts DROP COLUMN failure_kind; DROP TABLE storage_snapshots;`
const dropBatchPriority = dropStorageSnapshots + `ALTER TABLE batches DROP COLUMN priority;`
const dropRetention = dropBatchPriority + `ALTER TABLE batches DROP COLUMN ttl_sec;
ALTER TABLE batches DROP COLUMN expires_at;`
const dropWorkspace = dropRetention + `ALTER TABLE jobs DROP COLUMN workspace_cleaned;`
const dropRetryBase = dropWorkspace + `ALTER TABLE jobs DROP COLUMN retry_base;`
const dropJobRevisions = dropRetryBase + `DROP TABLE job_revisions;
ALTER TABLE jobs DROP COLUMN config_revision;
ALTER TABLE job_attempts DROP COLUMN config_revision;
`
const dropExternalResources = dropJobRevisions + `DROP TABLE external_resources;`
const dropResources = dropExternalResources + `ALTER TABLE nodes DROP COLUMN resource_root;`
const dropBatchPause = dropResources + `ALTER TABLE batches DROP COLUMN paused;`
const dropNodeConnection = dropBatchPause + `ALTER TABLE nodes DROP COLUMN auto_connect;`
const dropStorage = dropNodeConnection + `
ALTER TABLE jobs DROP COLUMN storage_id;
ALTER TABLE job_attempts DROP COLUMN storage_id;
`

const dropPurge = dropStorage + `ALTER TABLE jobs DROP COLUMN inject_python;
ALTER TABLE batches DROP COLUMN archived_at;
ALTER TABLE batches DROP COLUMN archive_token;
ALTER TABLE batches DROP COLUMN purge_pending;
ALTER TABLE batches DROP COLUMN purge_error;
ALTER TABLE job_attempts DROP COLUMN output_dir;
ALTER TABLE job_attempts DROP COLUMN output_removed;
`

const dropJobAttempts = dropPurge + `DROP TABLE job_attempts;
ALTER TABLE jobs DROP COLUMN silent_cancel;
`

func TestUpgradeJobAttempts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v4.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(dropJobAttempts + `
		PRAGMA user_version=4;
		INSERT INTO batches(id,created_at,updated_at) VALUES('b',1,1);
		INSERT INTO jobs(id,batch_id,name,command_json,attempt,execution_id,status,exit_code,failure_reason,assigned_node,started_at,finished_at,created_at,updated_at) VALUES
		('failed','b','failed','["false"]',3,'last','failed',1,'exit 1','node',4,5,1,5),
		('cancelled','b','cancelled','["false"]',2,'','cancelled',NULL,'','',0,0,1,5),
		('running','b','running','["true"]',2,'live','running',NULL,'','node',3,0,1,5);`); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := t.Context()
	job, _, err := s.RetryJob(ctx, "failed")
	if err != nil || job.SilentCancel || job.ExecutionID != "" {
		t.Fatalf("retry after migration: %+v, %v", job, err)
	}
	for _, id := range []string{"cancelled", "running"} {
		attempts, err := s.ListJobAttempts(ctx, id)
		if err != nil || len(attempts) != 0 {
			t.Fatalf("incorrect history for %s: %+v, %v", id, attempts, err)
		}
	}
	history, err := s.ListJobAttempts(ctx, "failed")
	if err != nil || len(history) != 1 {
		t.Fatalf("history: %+v, %v", history, err)
	}
	a := history[0]
	if a.Attempt != 3 || a.ExecutionID != "last" || a.AssignedNode != "node" || a.Status != model.JobStatusFailed ||
		a.ExitCode == nil || *a.ExitCode != 1 || a.FailureReason != "exit 1" || a.StartedAt != 4 || a.FinishedAt != 5 {
		t.Fatalf("incorrect migrated attempt: %+v", a)
	}
}

func TestJobAttemptAtomicity(t *testing.T) {
	ctx := t.Context()
	s := openTestStore(t)
	if err := s.CreateBatch(ctx, &model.Batch{ID: "b"}); err != nil {
		t.Fatal(err)
	}
	job := &model.Job{ID: "j", Name: "test", BatchID: "b", Command: []string{"true"}, Status: model.JobStatusRunning,
		AssignedNode: "node", Attempt: 1, ExecutionID: "first", StartedAt: 3}
	if err := s.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE TRIGGER reject_attempt AFTER INSERT ON job_attempts
		BEGIN SELECT RAISE(ABORT, 'storage failed'); END;`); err != nil {
		t.Fatal(err)
	}
	job.Status = model.JobStatusFailed
	job.FailureReason = "worker lost"
	job.FinishedAt = 7
	for _, save := range []func() error{
		func() error { return s.UpdateJob(ctx, job) },
		func() error { return s.RequeueFailedJob(ctx, job) },
	} {
		if err := save(); err == nil {
			t.Fatal("expected write error")
		}
		stored, err := s.GetJob(ctx, job.ID)
		if err != nil || stored.Status != model.JobStatusRunning || stored.ExecutionID != "first" {
			t.Fatalf("partial update: %+v, %v", stored, err)
		}
		if job.Status != model.JobStatusFailed || job.ExecutionID != "first" {
			t.Fatalf("caller state cleared after failed write: %+v", job)
		}
	}
	if _, err := s.db.Exec("DROP TRIGGER reject_attempt"); err != nil {
		t.Fatal(err)
	}
	if err := s.RequeueFailedJob(ctx, job); err != nil || job.Status != model.JobStatusQueued || job.ExecutionID != "" {
		t.Fatalf("requeue: %+v, %v", job, err)
	}
	// A GPU placement reservation revoked before launch is not an outcome.
	job.Attempt, job.Status, job.ExecutionID = 2, model.JobStatusSyncing, "reservation"
	if err := s.UpdateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	job.Attempt, job.Status, job.ExecutionID = 1, model.JobStatusQueued, ""
	if err := s.UpdateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	// Cancelling an unassigned retry must preserve the last executed outcome.
	job.Status, job.FailureReason = model.JobStatusCancelled, ""
	if err := s.UpdateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	job, _, err := s.RetryJob(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	job.Attempt, job.ExecutionID, job.Status, job.FailureReason = 2, "second", model.JobStatusFailed, "sync failed"
	if err := s.UpdateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	job.FailureReason = "later edit"
	if err := s.UpdateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	history, err := s.ListJobAttempts(ctx, job.ID)
	if err != nil || len(history) != 2 || history[0].FailureReason != "worker lost" || history[0].ExecutionID != "first" ||
		history[1].FailureReason != "sync failed" || history[1].ExitCode != nil || history[1].ExecutionID != "second" {
		t.Fatalf("unexpected history: %+v, %v", history, err)
	}
	if _, err := s.db.ExecContext(ctx, "DELETE FROM jobs WHERE id=?", job.ID); err != nil {
		t.Fatal(err)
	}
	if history, err := s.ListJobAttempts(ctx, job.ID); err != nil || len(history) != 0 {
		t.Fatalf("attempts retained after job deletion: %+v, %v", history, err)
	}
}

func TestSilentCancelRetry(t *testing.T) {
	ctx := t.Context()
	s := openTestStore(t)
	if err := s.CreateBatch(ctx, &model.Batch{ID: "b"}); err != nil {
		t.Fatal(err)
	}
	job := &model.Job{ID: "j", Name: "sample", Command: []string{"run"}, BatchID: "b", Status: model.JobStatusRunning,
		ExecutionID: "run", Attempt: 1}
	if err := s.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	request := *job
	if err := s.SetSilentCancel(ctx, &request, true); err != nil {
		t.Fatal(err)
	}
	job.Status = model.JobStatusCancelled
	if err := s.UpdateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	stored, err := s.GetJob(ctx, job.ID)
	if err != nil || !stored.SilentCancel {
		t.Fatalf("silent flag overwritten by stale update: %+v, %v", stored, err)
	}
	if data, err := json.Marshal(stored); err != nil || strings.Contains(strings.ToLower(string(data)), "silent") {
		t.Fatalf("internal flag exposed: %s, %v", data, err)
	}
	retry, _, err := s.RetryJob(ctx, job.ID)
	if err != nil || retry.SilentCancel {
		t.Fatalf("retry retained silent flag: %+v, %v", retry, err)
	}
	stored, err = s.GetJob(ctx, job.ID)
	if err != nil || stored.SilentCancel {
		t.Fatalf("retry retained stored flag: %+v, %v", stored, err)
	}
}

func TestUpgradePreservesOrdinaryBatchRetention(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v16.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(dropRetention + `PRAGMA user_version=16;
	INSERT INTO batches(id,archived,archived_at,created_at,updated_at) VALUES ('old',1,100,1,2);`); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	b, err := s.GetBatch(t.Context(), "old")
	if err != nil || !b.Archived || b.ArchivedAt != 100 || b.TTLSec != 0 || b.ExpiresAt != 0 || b.Priority != 0 {
		t.Fatal(b, err)
	}
}

func TestUpgradeV17AddsBatchPriority(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v17.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(dropBatchPriority + `PRAGMA user_version=17;
	INSERT INTO batches(id,created_at,updated_at) VALUES ('legacy',1,2);`); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	b, err := s.GetBatch(t.Context(), "legacy")
	if err != nil || b.Priority != 0 {
		t.Fatalf("legacy batch after v17->v19 upgrade: %+v %v", b, err)
	}
}

func TestUpgradeV18AddsStorageSnapshots(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v18.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(dropStorageSnapshots + `PRAGMA user_version=18;`); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	snap := &model.StorageSnapshot{
		Node:      "local",
		ScannedAt: 42,
		Jobs:      []model.StorageJob{},
		Resources: []model.StorageResource{{Scope: "project", Project: "vision", Name: "data", IsDir: true, StorageSize: model.StorageSize{Bytes: 128}}},
	}
	if err := s.SaveStorageSnapshot(t.Context(), snap); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkStorageSnapshotStale(t.Context(), "local"); err != nil {
		t.Fatal(err)
	}
	loaded, err := s.ListStorageSnapshots(t.Context())
	if err != nil || len(loaded) != 1 || !loaded[0].Stale || loaded[0].Resources[0].Bytes != 128 {
		t.Fatalf("persisted snapshot: %+v %v", loaded, err)
	}
}
