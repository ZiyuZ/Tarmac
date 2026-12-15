package store

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestJobRevisionsAcrossRetriesAndUpgrade(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "v13.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateBatch(ctx, &model.Batch{ID: "b"}); err != nil {
		t.Fatal(err)
	}
	j := &model.Job{ID: "j", Name: "example", BatchID: "b", Command: []string{"python", "old.py"}, Env: map[string]string{"X": "old"}, NodeReq: "node", GPUs: 1, CreatedAt: 10,
		Status: model.JobStatusFailed, Attempt: 1, ExecutionID: "first"}
	if err := s.CreateJob(ctx, j); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(dropJobRevisions + "PRAGMA user_version=13"); err != nil {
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
	queued, _, err := s.RetryJob(ctx, j.ID)
	if err != nil || queued.ConfigRevision != 1 {
		t.Fatalf("upgrade: %+v, %v", queued, err)
	}
	edit := JobEdit{ExpectedRevision: 1, ExpectedAttempt: new(1), JobOptions: model.JobOptions{Command: []string{"python", "train.py"}, Env: map[string]string{}, Node: new(""), GPUs: new(0)}}
	next, err := s.EditJob(ctx, j.ID, edit)
	if err != nil || next.ConfigRevision != 2 || next.NodeReq != "auto" || next.GPUs != 0 || len(next.Env) != 0 {
		t.Fatalf("edit: %+v, %v", next, err)
	}
	if err := s.UpdateJob(ctx, queued); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("stale state write: %v", err)
	}

	next.Attempt, next.ExecutionID, next.Status = 2, "second", model.JobStatusFailed
	if err := s.RequeueFailedJob(ctx, next); err != nil {
		t.Fatal(err)
	}
	edit.ExpectedRevision = 2
	edit.Command = []string{"stale"}
	if _, err := s.EditJob(ctx, j.ID, edit); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("stale attempt: %v", err)
	}
	next.Attempt, next.ExecutionID, next.Status = 3, "third", model.JobStatusRunning
	for _, status := range []model.JobStatus{model.JobStatusRunning, model.JobStatusSucceeded} {
		next.Status = status
		if err := s.UpdateJob(ctx, next); err != nil {
			t.Fatal(err)
		}
		h, err := s.ListJobRevisions(ctx, j.ID)
		if err != nil || len(h) != 2 || h[0].Revision != 2 || !h[0].Config.Equal(next.Config()) || !slices.Equal(h[0].Attempts, []int{2, 3}) ||
			h[1].Revision != 1 || h[1].CreatedAt != 10 || !h[1].Config.Equal(j.Config()) || !slices.Equal(h[1].Attempts, []int{1}) {
			t.Fatalf("history (%s): %+v, %v", status, h, err)
		}
	}
	attempts, err := s.ListJobAttempts(ctx, j.ID)
	if err != nil || len(attempts) != 3 || attempts[0].ConfigRevision != 1 || attempts[1].ConfigRevision != 2 || attempts[2].ConfigRevision != 2 {
		t.Fatalf("attempts: %+v, %v", attempts, err)
	}
	if _, err := s.db.Exec("DELETE FROM jobs WHERE id='j'"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM job_revisions").Scan(&n); err != nil || n != 0 {
		t.Fatalf("orphan snapshots: %d, %v", n, err)
	}
}

func TestEditAtomicityAndConcurrentEdits(t *testing.T) {
	ctx := t.Context()
	s := openTestStore(t)
	job := &model.Job{ID: "j", BatchID: "b", Name: "test", Command: []string{"old"}}
	if _, err := s.SubmitJobs(ctx, &model.Batch{ID: "b"}, []JobSubmission{{Job: job}}); err != nil {
		t.Fatal(err)
	}
	edit := JobEdit{ExpectedRevision: 1, ExpectedAttempt: new(0), JobOptions: model.JobOptions{Command: []string{"new"}}}
	if _, err := s.db.Exec(`CREATE TRIGGER fail_edit AFTER UPDATE ON jobs BEGIN SELECT RAISE(ABORT,'storage failure'); END;`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.EditJob(ctx, "j", edit); err == nil {
		t.Fatal("expected write failure")
	}
	if h, err := s.ListJobRevisions(ctx, "j"); err != nil || len(h) != 1 || !h[0].Config.Equal(job.Config()) {
		t.Fatalf("partial write: %+v, %v", h, err)
	}
	if _, err := s.db.Exec("DROP TRIGGER fail_edit"); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for range 2 {
		go func() { _, err := s.EditJob(ctx, "j", edit); results <- err }()
	}
	a, b := <-results, <-results
	if a != nil {
		a, b = b, a
	}
	if a != nil || !errors.Is(b, model.ErrConflict) {
		t.Fatalf("concurrent edits: %v, %v", a, b)
	}
}

func TestUpgradeZeroJobRevisionsAndRetryConfig(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "v14.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateBatch(ctx, &model.Batch{ID: "b"}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"original", "edited"} {
		j := &model.Job{ID: id, BatchID: "b", Name: id, Command: []string{"old"}, Status: model.JobStatusFailed, ExecutionID: id, Attempt: 1, MaxRetries: 3}
		if err := s.CreateJob(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.Exec(dropRetryBase + `
		INSERT INTO job_revisions(job_id, revision, changed_at, config_json)
		  VALUES('edited', 1, 20, '{"command":["old"]}');
		UPDATE jobs SET command_json='["new"]' WHERE id='edited';
		UPDATE jobs SET config_revision=0;
		UPDATE job_attempts SET config_revision=0;
		PRAGMA user_version=14;`); err != nil {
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

	for id, rev := range map[string]int{"original": 1, "edited": 2} {
		job, err := s.EditJob(ctx, id, JobEdit{ExpectedRevision: rev, ExpectedAttempt: new(1), JobOptions: model.JobOptions{MaxRetries: new(0)}})
		if err != nil || job.ConfigRevision != rev+1 || job.Status != model.JobStatusFailed || job.MaxRetries != 0 {
			t.Fatalf("%s: %+v %v", id, job, err)
		}
		rows, err := s.ListJobRevisions(ctx, id)
		if err != nil || len(rows) != rev+1 || rows[0].Config.MaxRetries != 0 || rows[rev].Config.MaxRetries != 3 ||
			!slices.Equal(rows[rev].Attempts, []int{1}) || len(rows[0].Attempts) != 0 {
			t.Fatalf("%s history %+v: %v", id, rows, err)
		}
	}
}

func TestUpgradeWorkspaceHistory(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "v15.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.db.Exec(dropWorkspace + `
		PRAGMA user_version=15;
		INSERT INTO batches(id,project_dir,created_at,updated_at) VALUES('b','/project',1,1);
		INSERT INTO jobs(id,batch_id,name,command_json,work_dir,status,config_revision,inject_python,collect_glob,sync_summary_json,created_at,updated_at) VALUES
		('a','b','a','["old"]','','failed',1,0,'','{"skipped_local":true}',1,1),
		('b','b','b','["new"]','/p','failed',2,1,'*.csv','{"skipped_local":true,"target_dir":"/p"}',1,1),
		('c','b','c','["run"]','/p','succeeded',1,0,'','{"target_dir":"/remote/p"}',1,1);
		INSERT INTO job_deps(job_id,depends_on_job_id) VALUES('b','a');
		INSERT INTO job_revisions(job_id,revision,changed_at,config_json) VALUES('b',1,1,'{"command":["old"]}');`)
	if err != nil {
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
	for id, mode := range map[string]model.SyncMode{"a": model.SyncNoWorkDir, "b": model.SyncLocal, "c": model.SyncTransferred} {
		j, err := s.GetJob(ctx, id)
		if err != nil || j.SyncSummary == nil || j.SyncSummary.Mode != mode || j.SyncSummary.SourceDir != j.WorkDir || (id == "a" && j.WorkDir != "") {
			t.Fatalf("%s: %+v %v", id, j, err)
		}
	}
	h, err := s.ListJobRevisions(ctx, "b")
	if err != nil || len(h) != 2 || h[1].Config.WorkDir != "/p" || !h[1].Config.InjectPython || h[1].Config.CollectGlob != "*.csv" ||
		!slices.Equal(h[1].Config.DependsOn, []string{"a"}) {
		t.Fatalf("snapshot: %+v %v", h, err)
	}
}

func TestWorkspaceResetConsumedOnce(t *testing.T) {
	ctx := t.Context()
	s := openTestStore(t)
	job := &model.Job{ID: "j", BatchID: "b", Name: "x", WorkDir: "/project", CleanWorkspace: true, Command: []string{"train"}}
	if _, err := s.SubmitJobs(ctx, &model.Batch{ID: "b"}, []JobSubmission{{Job: job}}); err != nil {
		t.Fatal(err)
	}
	job.WorkspaceCleaned = true
	job.Status, job.Attempt, job.ExecutionID = model.JobStatusFailed, 1, "exec"
	job.GitCommit, job.GitDirty, job.GitDiff, job.OutputDir = "abc", true, "diff", "/out"
	job.SyncSummary = &model.SyncSummary{Mode: model.SyncTransferred, SourceDir: job.WorkDir}
	if err := s.RequeueFailedJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetJob(ctx, "j")
	if err != nil || !got.CleanWorkspace || got.NeedsWorkspaceReset() || got.GitCommit != "" || got.GitDirty || got.GitDiff != "" || got.SyncSummary != nil || got.OutputDir != "" {
		t.Fatalf("stale execution: %+v %v", got, err)
	}
	attempts, err := s.ListJobAttempts(ctx, "j")
	if err != nil || len(attempts) != 1 || attempts[0].OutputDir != "/out" {
		t.Fatalf("history: %+v %v", attempts, err)
	}
}
