package controller

import (
	"bytes"
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/results"
)

func TestExecutionResultsAPI(t *testing.T) {
	env := setupTestController(t)
	ctx := t.Context()
	if err := env.store.CreateBatch(ctx, &model.Batch{ID: "experiment"}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b"} {
		job := &model.Job{ID: id, BatchID: "experiment", Name: id, Command: []string{"true"}, Status: model.JobStatusSucceeded, Attempt: 2, ExecutionID: "run-" + id, Env: map[string]string{"PRIVATE": "private-value"}}
		if err := env.store.CreateJob(ctx, job); err != nil {
			t.Fatal(err)
		}
		for _, m := range []*model.JobMetric{
			{JobID: id, ExecutionID: "old-" + id, Conclusion: "obsolete", Config: json.RawMessage(`{"secret":"private-value"}`)},
			{JobID: id, ExecutionID: job.ExecutionID, Config: json.RawMessage(`{"nested":[{},false,9007199254740993]}`)},
			{JobID: id, ExecutionID: job.ExecutionID, Conclusion: "ready", Phase: "val", Metrics: map[string]float64{"AP": 0.8}},
		} {
			if err := env.store.InsertJobMetric(ctx, m); err != nil {
				t.Fatal(err)
			}
		}
	}
	get := func(path string, out any) {
		t.Helper()
		code, data := doJSONReq(t, "GET", env.baseURL+"/api/"+path, nil)
		if code != http.StatusOK || bytes.Contains(data, []byte("private-value")) || json.Unmarshal(data, out) != nil {
			t.Fatalf("%s: %d %s", path, code, data)
		}
	}
	var row results.Row
	get("results/a?objective=val/AP", &row)
	if row.Selected == nil || row.Selected.Value != 0.8 || row.Conclusion != "ready" || !bytes.Contains(row.Config, []byte("9007199254740993")) {
		t.Fatalf("%+v", row)
	}
	var batch results.Batch
	get("results/experiment", &batch)
	if batch.Counts[model.JobStatusSucceeded] != 2 || len(batch.Rows) != 2 {
		t.Fatalf("%+v", batch)
	}
	var cmp results.Comparison
	get("compare?id=b&id=a&baseline=a", &cmp)
	if cmp.Baseline != "a" || cmp.Differences[0].JobID != "b" {
		t.Fatalf("%+v", cmp)
	}
	var d diagnosis
	get("jobs/a/diagnose", &d)
	if d.ExecutionID != "run-a" || d.NodeStatus != "" || d.JobID != "a" {
		t.Fatalf("%+v", d)
	}
	for _, path := range []string{"compare", "compare?id=a&id=a", "compare?id=experiment&baseline=c", "results/a?goal=max", "results/experiment?objective=val/loss"} {
		if code, _ := doJSONReq(t, "GET", env.baseURL+"/api/"+path, nil); code != http.StatusBadRequest {
			t.Errorf("%s: %d", path, code)
		}
	}
}

func TestDiagnosisUsesCurrentEvidence(t *testing.T) {
	node := &model.Node{Status: model.NodeStatusOnline, LastSeenAt: 999, ExecutionActivity: map[string]model.ExecutionActivity{"now": {SampledAt: 998, Stopped: true, ReportAt: 990}}}
	job := &model.Job{Status: model.JobStatusRunning, ExecutionID: "now"}
	d := diagnosis{At: 1000, Progress: &model.JobProgress{}, ProgressAge: ageSec(1000, 500)}
	d.inspect(node, job)
	if !slices.Equal(d.Observations, []string{"process_stopped", "progress_unchanged"}) || *d.ReportAge != 10 {
		t.Fatalf("%+v", d)
	}
	d = diagnosis{At: 1100}
	d.inspect(node, job)
	if !slices.Equal(d.Observations, []string{"heartbeat_stale"}) {
		t.Fatalf("%+v", d)
	}
}
