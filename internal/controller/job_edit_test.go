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
	jobs := []store.JobSubmission{
		{Job: &model.Job{ID: "prep", Name: "prep", BatchID: "b", Command: []string{"true"}, Priority: 12}},
		{Job: before},
		{Job: &model.Job{ID: "eval", Name: "eval", BatchID: "b", Command: []string{"true"}, DependsOn: []string{"train"}}},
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
		`,"work_dir":null`, `,"work_dir":"  "`, `,"collect_glob":"["`, `,"clean_workspace":true`, `,"depends_on":[null]`,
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
	if _, err := env.store.SubmitJobs(ctx, &model.Batch{ID: "b"}, []store.JobSubmission{{Job: j}}); err != nil {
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
	_, editErr := env.ctrl.editJob(ctx, j.ID, store.JobEdit{ExpectedRevision: 1, ExpectedAttempt: new(0), JobOptions: model.JobOptions{Command: []string{"new"}}})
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

func TestRepairJobWorkspaceAndDependencies(t *testing.T) {
	env := setupTestController(t)
	ctx := t.Context()
	project := t.TempDir()
	batch := &model.Batch{ID: "experiment", ProjectDir: project, NotifyOn: model.NotifyNone, NotifierRef: "orca:session"}
	if err := env.store.CreateBatch(ctx, batch); err != nil {
		t.Fatal(err)
	}
	for _, j := range []*model.Job{
		{ID: "a", Name: "prep"},
		{ID: "b", Name: "cache"},
		{ID: "j", Name: "train", Status: model.JobStatusFailed, Attempt: 1, ExecutionID: "original", AssignedNode: "remote",
			Priority: 7, FailureReason: "missing project", SyncSummary: &model.SyncSummary{Mode: model.SyncNoWorkDir}},
		{ID: "d", Name: "downstream"},
	} {
		j.BatchID, j.Command = batch.ID, []string{"train"}
		if err := env.store.CreateJob(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	if err := env.store.AddJobDep(ctx, "j", "a"); err != nil {
		t.Fatal(err)
	}
	if err := env.store.AddJobDep(ctx, "d", "j"); err != nil {
		t.Fatal(err)
	}
	url := env.baseURL + "/api/jobs/j"
	patch := map[string]any{"expected_status": "failed", "expected_attempt": 1, "expected_revision": 1,
		"work_dir": project, "inject_python": true, "clean_workspace": true, "collect_glob": "*.json"}
	for _, ref := range []string{"downstream", "j", "missing"} {
		patch["depends_on"] = []string{"cache", ref}
		if code, data := doJSONReq(t, "PATCH", url, patch); code != 400 {
			t.Fatalf("%s: %d %s", ref, code, data)
		}
		current, err := env.store.GetJob(ctx, "j")
		if err != nil || current.WorkDir != "" || current.ConfigRevision != 1 || !slices.Equal(current.DependsOn, []string{"a"}) {
			t.Fatalf("partial edit: %+v %v", current, err)
		}
	}
	patch["depends_on"] = []string{"cache", "b"}
	if code, data := doJSONReq(t, "PATCH", url, patch); code != 200 {
		t.Fatalf("edit: %d %s", code, data)
	}
	j, err := env.store.GetJob(ctx, "j")
	if err != nil || j.WorkDir != project || !j.InjectPython || !j.NeedsWorkspaceReset() || j.CollectGlob != "*.json" ||
		!slices.Equal(j.DependsOn, []string{"b"}) || j.Status != model.JobStatusFailed || j.Attempt != 1 || j.Priority != 7 ||
		j.BatchID != batch.ID || j.ExecutionID != "original" || j.SyncSummary == nil || j.SyncSummary.Mode != model.SyncNoWorkDir {
		t.Fatalf("repaired job: %+v %v", j, err)
	}
	b, err := env.store.GetBatch(ctx, batch.ID)
	if err != nil || b.NotifyOn != batch.NotifyOn || b.NotifierRef != batch.NotifierRef || b.ProjectDir != project {
		t.Fatalf("changed batch: %+v %v", b, err)
	}
	h, err := env.store.ListJobRevisions(ctx, "j")
	if err != nil || len(h) != 2 || !h[0].Config.Equal(j.Config()) || len(h[0].Attempts) != 0 || h[1].Config.WorkDir != "" ||
		!slices.Equal(h[1].Attempts, []int{1}) || !slices.Equal(h[1].Config.DependsOn, []string{"a"}) {
		t.Fatalf("history: %+v %v", h, err)
	}
	code, data := doJSONReq(t, "GET", url+"/diagnose", nil)
	var diag diagnosis
	if code != 200 || json.Unmarshal(data, &diag) != nil || diag.SyncMode != model.SyncNoWorkDir {
		t.Fatalf("diagnosis: %s", data)
	}
}

// A configuration returned by history must be usable as a complete edit,
// including an empty environment and dependency list.
func TestJobConfigRoundTrip(t *testing.T) {
	env := setupTestController(t)
	url := env.baseURL + "/api/jobs"
	code, body := doJSONReq(t, "POST", url, map[string]any{"command": []string{"true"}, "node": "absent"})
	var job model.Job
	if code != 201 || json.Unmarshal(body, &job) != nil {
		t.Fatalf("create: %d %s", code, body)
	}
	url += "/" + job.ID
	code, body = doJSONReq(t, "GET", url+"/revisions", nil)
	var history []struct {
		Config map[string]any `json:"config"`
	}
	if code != 200 || json.Unmarshal(body, &history) != nil || len(history) != 1 {
		t.Fatalf("history: %d %s", code, body)
	}
	edit := history[0].Config
	edit["expected_status"], edit["expected_revision"], edit["expected_attempt"] = job.Status, job.ConfigRevision, job.Attempt
	code, body = doJSONReq(t, "PATCH", url, edit)
	var current model.Job
	if code != 200 || json.Unmarshal(body, &current) != nil || current.ConfigRevision != job.ConfigRevision {
		t.Fatalf("no-op: %d %s", code, body)
	}
}

func TestEditPreservesPublishedQueueReasons(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	j := &model.Job{ID: "edit", Name: "edit", BatchID: "b", Command: []string{"old"}}
	if _, err := db.SubmitJobs(ctx, &model.Batch{ID: "b"}, []store.JobSubmission{{Job: j}}); err != nil {
		t.Fatal(err)
	}
	c := New(Config{}, db, nil, nil, nil)
	snapshot := map[string][]model.QueueReason{"edit": {{Code: "offline"}}, "other": {{Code: "paused"}}}
	c.queueReasons = snapshot
	edited, err := c.editJob(ctx, j.ID, store.JobEdit{ExpectedRevision: 1, ExpectedAttempt: new(0), JobOptions: model.JobOptions{Command: []string{"new"}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot["edit"]) != 1 || len(edited.QueueReasons) != 0 || len(c.queueReasons["other"]) != 1 {
		t.Fatalf("snapshot=%v, current=%v, edited=%v", snapshot, c.queueReasons, edited.QueueReasons)
	}
}
