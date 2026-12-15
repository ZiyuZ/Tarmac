package controller

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func TestBatchPauseDuringExecution(t *testing.T) {
	env := setupTestController(t)
	registerAndStartLocalNode(t, env)
	dir := t.TempDir()
	submit := func(batch, name, command string) model.Job {
		t.Helper()
		code, data := doJSONReq(t, "POST", env.baseURL+"/api/jobs", map[string]any{
			"batch_id": batch, "name": name, "command": []string{command}, "work_dir": dir, "max_retries": 1,
		})
		var job model.Job
		if code != 201 || json.Unmarshal(data, &job) != nil {
			t.Fatalf("submit: %d %s", code, data)
		}
		return job
	}
	wait := func(id string, status model.JobStatus) *model.Job {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			got, err := env.store.GetJob(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			if got.Status == status {
				return got
			}
			if time.Now().After(deadline) || got.Status.IsTerminal() {
				t.Fatalf("want %s, got %+v", status, got)
			}
		}
	}
	action := func(path string) {
		t.Helper()
		code, data := doJSONReq(t, "POST", env.baseURL+"/api/batches/train/"+path, nil)
		if code != 200 {
			t.Fatalf("%s: %d %s", path, code, data)
		}
	}
	// Keep the original process alive until the controller acknowledges pause.
	first := submit("train", "first", `
		if [ ! -e marker ]; then
			n=0
			while [ ! -e release ]; do
				n=$((n+1))
				if [ "$n" -gt 200 ]; then exit 2; fi
				sleep .05
			done
			echo finished > marker
			exit 1
		fi`)
	started := wait(first.ID, model.JobStatusRunning)
	action("pause")
	appended := submit("train", "extra", "true")
	code, data := doJSONReq(t, "GET", env.baseURL+"/api/jobs/"+appended.ID+"/diagnose", nil)
	var d diagnosis
	if code != 200 || json.Unmarshal(data, &d) != nil || len(d.Queue) != 1 || d.Queue[0].Code != "batch_paused" {
		t.Fatalf("diagnose: %d %s", code, data)
	}
	if now := wait(first.ID, model.JobStatusRunning); now.ExecutionID != started.ExecutionID {
		t.Fatal("pause replaced the running execution")
	}
	if err := os.WriteFile(filepath.Join(dir, "release"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	wait(first.ID, model.JobStatusQueued)
	if _, err := os.Stat(filepath.Join(dir, "marker")); err != nil {
		t.Fatal("original command did not finish", err)
	}
	other := submit("validation", "check", "true")
	wait(other.ID, model.JobStatusSucceeded)
	for id, attempt := range map[string]int{first.ID: 1, appended.ID: 0} {
		got, err := env.store.GetJob(t.Context(), id)
		if err != nil || got.Status != model.JobStatusQueued || got.ExecutionID != "" || got.Attempt != attempt {
			t.Fatalf("unexpected dispatch while paused: %+v %v", got, err)
		}
	}
	action("resume")
	if got := wait(first.ID, model.JobStatusSucceeded); got.Attempt != 2 {
		t.Fatalf("retry count: %d", got.Attempt)
	}
	wait(appended.ID, model.JobStatusSucceeded)
}

type pauseSyncClient struct {
	placementClient
	onSync func()
}

func (c *pauseSyncClient) SyncPlan(context.Context, model.SyncPlanRequest) (*model.SyncPlanResponse, error) {
	c.onSync()
	return &model.SyncPlanResponse{}, nil
}

func TestPauseWhileSyncingReleasesReservation(t *testing.T) {
	env := setupTestController(t)
	ctx := t.Context()
	job := &model.Job{BatchID: "sync", ID: "job", Name: "sync", WorkDir: t.TempDir(), Command: []string{"true"}}
	if _, err := env.store.SubmitJobs(ctx, &model.Batch{ID: job.BatchID}, []store.JobSubmission{{Job: job}}); err != nil {
		t.Fatal(err)
	}
	node := &model.Node{ID: "remote", Kind: model.NodeKindSSH, DataDir: env.workerDir}
	client := &pauseSyncClient{onSync: func() {
		code, data := doJSONReq(t, "POST", env.baseURL+"/api/batches/sync/pause", nil)
		if code != 200 {
			t.Fatalf("pause: %d %s", code, data)
		}
	}}
	env.ctrl.transport.RegisterDirect(node, client)
	plan := &placement{node: node, storageID: "test", targetDir: "/project"}
	if err := env.ctrl.dispatchJob(ctx, job, plan); !errors.Is(err, errQueueChanged) {
		t.Fatalf("dispatch: %v", err)
	}
	saved, err := env.store.GetJob(ctx, job.ID)
	if err != nil || saved.Status != model.JobStatusQueued || saved.AssignedNode != "" || saved.ExecutionID != "" || saved.Attempt != 0 || len(client.started) != 0 {
		t.Fatalf("reservation not released: %+v %v", saved, err)
	}
}
