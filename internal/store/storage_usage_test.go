package store

import (
	"reflect"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestStorageJobs(t *testing.T) {
	ctx := t.Context()
	s := openTestStore(t)
	for _, id := range []string{"active", "archived"} {
		if err := s.CreateBatch(ctx, &model.Batch{ID: id}); err != nil {
			t.Fatal(err)
		}
	}
	create := func(job *model.Job) {
		t.Helper()
		job.Command = []string{"true"}
		if err := s.CreateJob(ctx, job); err != nil {
			t.Fatal(err)
		}
	}
	// A requested node is not a placement. An execution already queued on a
	// worker, however, has a location just like a running job.
	create(&model.Job{ID: "pending", Name: "pending", BatchID: "active", NodeReq: "a"})
	create(&model.Job{ID: "queued", Name: "queued", BatchID: "active", AssignedNode: "a", Attempt: 1, ExecutionID: "q", StorageID: "disk", OutputDir: "qdir"})
	job := &model.Job{ID: "running", Name: "train", BatchID: "active", WorkDir: "/src", AssignedNode: "a", Attempt: 1,
		ExecutionID: "first", StorageID: "disk", OutputDir: "out", Status: model.JobStatusFailed}
	create(job)
	update := func(node, storage, dir, execution string, status model.JobStatus) {
		t.Helper()
		job.Attempt++
		job.AssignedNode, job.StorageID, job.OutputDir, job.ExecutionID, job.Status = node, storage, dir, execution, status
		if err := s.UpdateJob(ctx, job); err != nil {
			t.Fatal(err)
		}
	}
	update("b", "different", "out", "second", model.JobStatusFailed)
	job, err := s.EditJob(ctx, job.ID, JobEdit{ExpectedRevision: 1, ExpectedAttempt: new(2), JobOptions: model.JobOptions{WorkDir: new("/new")}})
	if err != nil {
		t.Fatal(err)
	}
	update("a", "old", "out", "third", model.JobStatusFailed)
	update("a", "disk", "out", "fourth", model.JobStatusRunning)

	// An interrupted purge can remove the latest location while the jobs
	// table still references it. The other node still has its first attempt.
	job = &model.Job{ID: "done", Name: "evaluation", BatchID: "archived", AssignedNode: "b", Attempt: 1,
		ExecutionID: "old", StorageID: "volume", OutputDir: "results", Status: model.JobStatusFailed}
	create(job)
	update("a", "disk", "results", "last", model.JobStatusSucceeded)
	if _, err := s.ArchiveCompletedBatches(ctx, []string{"archived"}, nil); err != nil {
		t.Fatal(err)
	}
	batch, err := s.GetBatch(ctx, "archived")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.ClaimPurge(ctx, batch.ID, batch.ArchiveToken, false); err != nil {
		t.Fatal(err)
	}
	if err := s.ConfirmOutputRemoval(ctx, job.ID, "a", "results", "disk"); err != nil {
		t.Fatal(err)
	}

	done := StorageJob{ID: "done", BatchID: "archived", Name: "evaluation", Status: model.JobStatusSucceeded, Archived: true}
	pending := StorageJob{ID: "pending", BatchID: "active", Name: "pending", Status: model.JobStatusQueued}
	queued := StorageJob{ID: "queued", BatchID: "active", Name: "queued", Status: model.JobStatusQueued}
	running := StorageJob{ID: "running", BatchID: "active", Name: "train", WorkDir: "/new", Status: model.JobStatusRunning}
	check := func(node string, want ...StorageJob) {
		t.Helper()
		got, err := s.StorageJobs(ctx, node)
		if err != nil || len(got) != len(want) || len(got) > 0 && !reflect.DeepEqual(got, want) {
			t.Fatalf("node %q: got %+v, want %+v, err %v", node, got, want, err)
		}
	}
	check("", done, pending, queued, running)
	check("other")
	queued.Outputs = []StorageOutput{{"disk", "qdir", []string{"q"}}}
	running.Outputs = []StorageOutput{{"disk", "out", []string{"first", "fourth"}}, {"old", "out", []string{"third"}}}
	check("a", queued, running)
	done.Outputs = []StorageOutput{{"volume", "results", []string{"old"}}}
	running.WorkDir = "/src"
	running.Outputs = []StorageOutput{{"different", "out", []string{"second"}}}
	check("b", done, running)
}

func TestStorageJobsMissingHistory(t *testing.T) {
	ctx := t.Context()
	s := openTestStore(t)
	if err := s.CreateBatch(ctx, &model.Batch{ID: "b"}); err != nil {
		t.Fatal(err)
	}
	// The oldest attempt predates history tracking. The next one has an
	// execution ID but no verified storage or path. Neither means zero bytes.
	job := &model.Job{ID: "j", BatchID: "b", Name: "job", Command: []string{"true"}, Attempt: 2,
		AssignedNode: "a", ExecutionID: "older", Status: model.JobStatusFailed}
	if err := s.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	job.Attempt, job.ExecutionID, job.Status = 3, "newer", model.JobStatusFailed
	job.StorageID, job.OutputDir = "disk", "data"
	if err := s.RequeueFailedJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	jobs, err := s.StorageJobs(ctx, "a")
	want := []StorageOutput{{"", "", []string{"older"}}, {"disk", "data", []string{"newer"}}}
	if err != nil || len(jobs) != 1 || !jobs[0].IncompleteHistory || jobs[0].Status != model.JobStatusQueued || !reflect.DeepEqual(jobs[0].Outputs, want) {
		t.Fatalf("missing history: %+v %v", jobs, err)
	}
}
