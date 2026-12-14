package controller

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func TestEditJob(t *testing.T) {
	env := setupTestController(t)
	ctx := t.Context()
	before := &model.Job{ID: "train", Name: "train", BatchID: "b", DependsOn: []string{"prep"}, Priority: 11, CreatedAt: 100,
		Command: []string{"python", "train.py", "--raw", "/dataset"}, Env: map[string]string{"OLD": "1"}, MaxRetries: 2}
	jobs := []*model.Job{
		{ID: "prep", Name: "prep", BatchID: "b", Command: []string{"true"}, Priority: 12},
		before,
		{ID: "eval", Name: "eval", BatchID: "b", Command: []string{"true"}, DependsOn: []string{"train"}},
	}
	if _, err := env.store.SubmitJobs(ctx, &model.Batch{ID: "b"}, jobs); err != nil {
		t.Fatal(err)
	}
	url := env.baseURL + "/api/jobs/train"
	patch := map[string]any{"expected_revision": 1, "expected_attempt": 0, "command": []string{"python", "train.py"}, "env": map[string]string{"X": "two words"},
		"node": "carlaw", "gpus": 1, "require_tags": []string{"cuda"}, "min_vram_mb": 1000, "min_disk_gb": 12}
	status, data := doJSONReq(t, "PATCH", url, patch)
	var got model.Job
	if status != 200 || json.Unmarshal(data, &got) != nil || got.ConfigRevision != 2 || got.Attempt != 0 ||
		got.NodeReq != "carlaw" || got.GPUs != 1 || got.MinVRAMMB != 1000 || got.MinDiskGB != 12 || !slices.Equal(got.RequireTags, []string{"cuda"}) ||
		len(got.Env) != 1 || got.Env["X"] != "two words" || !slices.Equal(got.Command, []string{"python", "train.py"}) ||
		got.ID != before.ID || got.CreatedAt != 100 || got.Priority != 11 || got.MaxRetries != 2 || got.BatchID != "b" || !slices.Equal(got.DependsOn, before.DependsOn) {
		t.Fatalf("edit %d %s", status, data)
	}
	downstream, err := env.store.GetJob(ctx, "eval")
	if err != nil || !slices.Equal(downstream.DependsOn, []string{"train"}) {
		t.Fatalf("downstream: %+v %v", downstream, err)
	}
	if _, err := env.ctrl.claimJob(ctx, before, &placement{}); !errors.Is(err, errQueueChanged) {
		t.Fatalf("stale placement: %v", err)
	}
	if code, _ := doJSONReq(t, "PATCH", url, patch); code != 409 {
		t.Fatalf("stale revision: %d", code)
	}
	patch["expected_revision"] = 2
	if code, data := doJSONReq(t, "PATCH", url, patch); code != 200 {
		t.Fatalf("no-op: %d %s", code, data)
	}
	status, data = doJSONReq(t, "GET", url+"/revisions", nil)
	var h []model.JobRevision
	if status != 200 || json.Unmarshal(data, &h) != nil || len(h) != 2 || !h[0].Config.Equal(got.Config()) || !h[1].Config.Equal(before.Config()) || h[0].Attempts == nil || len(h[0].Attempts) != 0 {
		t.Fatalf("history %d %s", status, data)
	}
}

func TestEditJobGuardrails(t *testing.T) {
	env := setupTestController(t)
	ctx := t.Context()
	if err := env.store.CreateBatch(ctx, &model.Batch{ID: "b"}); err != nil {
		t.Fatal(err)
	}
	for _, j := range []*model.Job{
		{ID: "pending"}, {ID: "assigned", AssignedNode: "remote"}, {ID: "bound", ExecutionID: "x"},
		{ID: "sync", Status: model.JobStatusSyncing}, {ID: "running", Status: model.JobStatusRunning},
		{ID: "succeeded", Status: model.JobStatusSucceeded}, {ID: "cancelled", Status: model.JobStatusCancelled}, {ID: "collecting", Status: model.JobStatusCollecting},
	} {
		j.Name, j.BatchID, j.Command = j.ID, "b", []string{"true"}
		if err := env.store.CreateJob(ctx, j); err != nil {
			t.Fatal(err)
		}
		if j.ID != "pending" {
			code, data := doJSONReq(t, "PATCH", env.baseURL+"/api/jobs/"+j.ID, map[string]any{"expected_revision": 1, "expected_attempt": 0, "command": []string{"false"}})
			if code != 409 {
				t.Fatalf("%s: %d %s", j.ID, code, data)
			}
		}
	}
	url := env.baseURL + "/api/jobs/pending"
	for _, extra := range []string{
		"", `,"command":[]`, `,"command":[" "]`, `,"command":["a",null]`, `,"command":["a\u0000"]`, `,"node":null`,
		`,"max_retries":-1`, `,"max_retries":null`, `,"max_retries":1.5`,
		`,"gpus":-1`, `,"min_disk_gb":-1`, `,"min_vram_mb":-1`, `,"require_tags":[""]`, `,"env":{"A=B":"x"}`,
		`,"env":{"KEY":null}`, `,"env":null`, `,"priority":1,"gpus":1`, `,"gpus":1,"gpus":2`, `,"attempt":0`,
	} {
		payload := json.RawMessage(`{"expected_revision":1,"expected_attempt":0` + extra + "}")
		if code, data := doJSONReq(t, "PATCH", url, payload); code != 400 {
			t.Fatalf("%s: %d %s", payload, code, data)
		}
	}
	if code, _ := doJSONReq(t, "PATCH", url, map[string]int{"expected_revision": 1, "gpus": 1}); code != 400 {
		t.Fatalf("missing attempt: %d", code)
	}
}

func TestEditAndDispatchMutuallyExclusive(t *testing.T) {
	env := setupTestController(t)
	ctx := t.Context()
	j := &model.Job{ID: "race", BatchID: "b", Name: "race", Command: []string{"old"}}
	if _, err := env.store.SubmitJobs(ctx, &model.Batch{ID: "b"}, []*model.Job{j}); err != nil {
		t.Fatal(err)
	}
	plan := &placement{node: &model.Node{ID: "test-node", DataDir: t.TempDir()}}
	ready := make(chan struct{})
	claimed := make(chan error, 1)
	go func() {
		<-ready
		_, err := env.ctrl.claimJob(ctx, j, plan)
		claimed <- err
	}()
	close(ready)
	_, editErr := env.ctrl.editJob(ctx, j.ID, store.JobEdit{ExpectedRevision: 1, ExpectedAttempt: new(0), Command: []string{"new"}})
	dispatchErr := <-claimed
	current, err := env.store.GetJob(ctx, j.ID)
	if err != nil {
		t.Fatal(err)
	}
	if editErr == nil {
		if !errors.Is(dispatchErr, errQueueChanged) || current.ExecutionID != "" || current.Command[0] != "new" || current.ConfigRevision != 2 {
			t.Fatalf("stale dispatch succeeded after edit: %+v, %v", current, dispatchErr)
		}
	} else if !errors.Is(editErr, model.ErrConflict) || dispatchErr != nil || current.ExecutionID == "" || current.Command[0] != "old" || current.ConfigRevision != 1 {
		t.Fatalf("claimed job changed: %+v, edit=%v, dispatch=%v", current, editErr, dispatchErr)
	}
}
