package store

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestUpgradeDoesNotBackdatePurge(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "tarmac.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(dropPurge + `
 PRAGMA user_version=6;
 INSERT INTO batches(id, archived, created_at, updated_at) VALUES ('archived',1,1,2),('active',0,1,2);
 INSERT INTO jobs(id,batch_id,name,command_json,status,attempt,assigned_node,output_dir,execution_id,created_at,updated_at)
 VALUES ('j','archived','task','["true"]','succeeded',1,'node','data/jobs/archived/task','x',1,2);
 INSERT INTO job_attempts(job_id,attempt,execution_id,status,assigned_node,failure_reason,started_at,finished_at)
 VALUES ('j',1,'x','succeeded','node','',1,2);`); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	start := model.NowUnix()
	var token string
	for range 2 {
		st, err = Open(path)
		if err != nil {
			t.Fatal(err)
		}
		old, err := st.GetBatch(ctx, "archived")
		if err != nil || old.ArchivedAt < start || old.ArchiveToken == "" || old.PurgePending || old.UpdatedAt != 2 {
			t.Fatal(old, err)
		}
		if token != "" && old.ArchiveToken != token {
			t.Fatal("archive changed on restart")
		}
		token = old.ArchiveToken
		active, err := st.GetBatch(ctx, "active")
		if err != nil || active.ArchivedAt != 0 || active.ArchiveToken != "" {
			t.Fatal(active, err)
		}
		attempts, err := st.ListJobAttempts(ctx, "j")
		if err != nil || len(attempts) != 1 || attempts[0].OutputDir != "data/jobs/archived/task" || attempts[0].OutputRemoved {
			t.Fatal(attempts, err)
		}
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPurgeProtectsActiveDependents(t *testing.T) {
	ctx := t.Context()
	st, err := Open(filepath.Join(t.TempDir(), "tarmac.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for _, id := range []string{"parent", "child"} {
		if err := st.CreateBatch(ctx, &model.Batch{ID: id}); err != nil {
			t.Fatal(err)
		}
		status := model.JobStatusSucceeded
		if id == "child" {
			status = model.JobStatusQueued
		}
		if err := st.CreateJob(ctx, &model.Job{ID: id, BatchID: id, Name: "task", Command: []string{"true"}, Status: status}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.AddJobDep(ctx, "child", "parent"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ArchiveCompletedBatches(ctx, nil, nil); err != nil {
		t.Fatal(err)
	}
	parent, err := st.GetBatch(ctx, "parent")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ClaimPurge(ctx, parent.ID, parent.ArchiveToken); !errors.Is(err, model.ErrConflict) {
		t.Fatal(err)
	}
	child, err := st.GetJob(ctx, "child")
	if err != nil {
		t.Fatal(err)
	}
	child.Status = model.JobStatusSucceeded
	if err := st.UpdateJob(ctx, child); err != nil {
		t.Fatal(err)
	}
	if err := st.ClaimPurge(ctx, parent.ID, parent.ArchiveToken); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.RetryJob(ctx, "child"); !errors.Is(err, model.ErrConflict) {
		t.Fatal(err)
	}
	if err := st.FinishPurge(ctx, parent.ID, parent.ArchiveToken); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertNotificationLog(ctx, &model.NotificationLog{BatchID: parent.ID, EventType: "job_done", Status: "sent"}); err != nil {
		t.Fatal(err)
	}
	if logs, err := st.ListNotificationLogs(ctx, NotificationFilter{}); err != nil || len(logs) != 0 {
		t.Fatal("late notification recreated a record", logs, err)
	}
}

func TestPurgeNeedsAllPossibleOutputLocations(t *testing.T) {
	ctx := t.Context()
	st, err := Open(filepath.Join(t.TempDir(), "attempts.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for _, placement := range []string{"auto", "pinned"} {
		if err := st.CreateBatch(ctx, &model.Batch{ID: placement}); err != nil {
			t.Fatal(err)
		}
		job := &model.Job{ID: placement, BatchID: placement, Name: "work", Command: []string{"true"}, NodeReq: placement, AssignedNode: "pinned", Attempt: 3, ExecutionID: "latest", OutputDir: "jobs/" + placement + "/work", Status: model.JobStatusFailed}
		if err := st.CreateJob(ctx, job); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.ArchiveCompletedBatches(ctx, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := st.PurgeCandidate(ctx, "auto"); !errors.Is(err, model.ErrConflict) {
		t.Fatal("accepted missing worker history", err)
	}
	pinned, err := st.PurgeCandidate(ctx, "pinned")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ClaimPurge(ctx, pinned.ID, pinned.ArchiveToken); err != nil {
		t.Fatal(err)
	}
	if err := st.ConfirmOutputRemoval(ctx, "pinned", "pinned", "jobs/pinned/work"); err != nil {
		t.Fatal(err)
	}
	if err := st.FinishPurge(ctx, pinned.ID, pinned.ArchiveToken); err != nil {
		t.Fatal(err)
	}
}
