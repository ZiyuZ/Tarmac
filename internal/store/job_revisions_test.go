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
	edit := JobEdit{ExpectedRevision: 1, ExpectedAttempt: new(1), Command: []string{"python", "train.py"}, Env: map[string]string{}, Node: new(""), GPUs: new(0)}
	next, err := s.EditQueuedJob(ctx, j.ID, edit)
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
	if _, err := s.EditQueuedJob(ctx, j.ID, edit); !errors.Is(err, model.ErrConflict) {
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
	if _, err := s.SubmitJobs(ctx, &model.Batch{ID: "b"}, []*model.Job{job}); err != nil {
		t.Fatal(err)
	}
	edit := JobEdit{ExpectedRevision: 1, ExpectedAttempt: new(0), Command: []string{"new"}}
	if _, err := s.db.Exec(`CREATE TRIGGER fail_edit AFTER UPDATE ON jobs BEGIN SELECT RAISE(ABORT,'storage failure'); END;`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.EditQueuedJob(ctx, "j", edit); err == nil {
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
		go func() { _, err := s.EditQueuedJob(ctx, "j", edit); results <- err }()
	}
	a, b := <-results, <-results
	if a != nil {
		a, b = b, a
	}
	if a != nil || !errors.Is(b, model.ErrConflict) {
		t.Fatalf("concurrent edits: %v, %v", a, b)
	}
}
