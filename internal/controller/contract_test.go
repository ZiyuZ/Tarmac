package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/transport"
)

func TestUpdateNodePreservesOmittedPriorityAndDefault(t *testing.T) {
	env := setupTestController(t)

	code, body := doJSONReq(t, http.MethodPost, env.baseURL+"/api/nodes", map[string]any{
		"id":         "n1",
		"kind":       model.NodeKindSSH,
		"ssh_host":   "host1",
		"priority":   7,
		"is_default": true,
	})
	if code != http.StatusCreated {
		t.Fatalf("create node: %d %s", code, body)
	}

	// Update only tags; omitted priority and is_default must be preserved.
	code, body = doJSONReq(t, http.MethodPut, env.baseURL+"/api/nodes/n1", map[string]any{
		"tags": []string{"gpu-a"},
	})
	if code != http.StatusOK {
		t.Fatalf("update node: %d %s", code, body)
	}
	var updated model.Node
	if err := json.Unmarshal(body, &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Priority != 7 || !updated.IsDefault || len(updated.Tags) != 1 || updated.Tags[0] != "gpu-a" {
		t.Fatalf("omitted fields overwritten: %+v", updated)
	}

	// Explicit zero/false must still update.
	code, body = doJSONReq(t, http.MethodPut, env.baseURL+"/api/nodes/n1", map[string]any{
		"priority":   0,
		"is_default": false,
	})
	if code != http.StatusOK {
		t.Fatalf("update node zero: %d %s", code, body)
	}
	if err := json.Unmarshal(body, &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Priority != 0 || updated.IsDefault {
		t.Fatalf("explicit zero/false ignored: %+v", updated)
	}
}

func TestJobMetricsByAttemptNumber(t *testing.T) {
	env := setupTestController(t)
	ctx := context.Background()

	job := &model.Job{
		ID:          "j-att",
		BatchID:     "b-att",
		Name:        "train",
		Command:     []string{"echo", "ok"},
		Status:      model.JobStatusFailed,
		Attempt:     1,
		ExecutionID: "exec-1",
	}
	if err := env.store.CreateBatch(ctx, &model.Batch{ID: "b-att"}); err != nil {
		t.Fatal(err)
	}
	if err := env.store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := env.store.UpdateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	job.Status = model.JobStatusSucceeded
	job.Attempt = 2
	job.ExecutionID = "exec-2"
	if err := env.store.UpdateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := env.store.InsertJobMetric(ctx, &model.JobMetric{
		JobID: "j-att", ExecutionID: "exec-1", ReportIndex: 1, Metrics: map[string]float64{"loss": 0.9},
	}); err != nil {
		t.Fatal(err)
	}
	if err := env.store.InsertJobMetric(ctx, &model.JobMetric{
		JobID: "j-att", ExecutionID: "exec-2", ReportIndex: 1, Metrics: map[string]float64{"loss": 0.2},
	}); err != nil {
		t.Fatal(err)
	}

	code, body := doJSONReq(t, http.MethodGet, env.baseURL+"/api/jobs/j-att/metrics?attempt=1", nil)
	var rows []model.JobMetric
	if code != http.StatusOK || json.Unmarshal(body, &rows) != nil || len(rows) != 1 || rows[0].Metrics["loss"] != 0.9 {
		t.Fatalf("attempt=1: %d %s", code, body)
	}
	code, body = doJSONReq(t, http.MethodGet, env.baseURL+"/api/jobs/j-att/metrics?attempt=2", nil)
	if code != http.StatusOK || json.Unmarshal(body, &rows) != nil || len(rows) != 1 || rows[0].Metrics["loss"] != 0.2 {
		t.Fatalf("attempt=2: %d %s", code, body)
	}
	code, _ = doJSONReq(t, http.MethodGet, env.baseURL+"/api/jobs/j-att/metrics?attempt=0", nil)
	if code != http.StatusBadRequest {
		t.Fatalf("attempt=0 expected 400, got %d", code)
	}
}

func TestEventHubOverflowQueuesResync(t *testing.T) {
	hub := NewEventHub()
	ch, unsub := hub.Subscribe()
	defer unsub()

	for i := range 70 {
		hub.Publish("job_updated", map[string]int{"i": i})
	}
	if len(ch) != 65 {
		t.Fatalf("expected 64 buffered + 1 resync, got %d", len(ch))
	}
	var last SSEEvent
	for range 65 {
		last = <-ch
	}
	if last.Type != "resync" {
		t.Fatalf("expected tail event to be resync, got %q", last.Type)
	}
}

type fakeIncrementalClient struct {
	transport.WorkerClient
	chunks  map[int64][]model.WorkerMetricEntry
	nextOff map[int64]int64
	calls   []int64
}

func (f *fakeIncrementalClient) MetricsFrom(_ context.Context, _ string, afterOffset int64) ([]model.WorkerMetricEntry, int64, bool, error) {
	f.calls = append(f.calls, afterOffset)
	return f.chunks[afterOffset], f.nextOff[afterOffset], true, nil
}

func TestMergeReportsUsesIncrementalOffset(t *testing.T) {
	env := setupTestController(t)
	ctx := context.Background()
	if err := env.store.CreateBatch(ctx, &model.Batch{ID: "b-inc"}); err != nil {
		t.Fatal(err)
	}
	job := &model.Job{
		ID:          "j-inc",
		BatchID:     "b-inc",
		Name:        "train",
		Command:     []string{"true"},
		Status:      model.JobStatusRunning,
		Attempt:     1,
		ExecutionID: "exec-inc",
	}
	if err := env.store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	client := &fakeIncrementalClient{
		chunks: map[int64][]model.WorkerMetricEntry{
			0:   {{Timestamp: 10, Metrics: map[string]float64{"loss": 0.8}}},
			120: {{Timestamp: 20, Metrics: map[string]float64{"loss": 0.4}}},
			240: {},
		},
		nextOff: map[int64]int64{0: 120, 120: 240, 240: 240},
	}

	if err := env.ctrl.mergeReports(ctx, client, job, 0); err != nil {
		t.Fatal(err)
	}
	if err := env.ctrl.mergeReports(ctx, client, job, 0); err != nil {
		t.Fatal(err)
	}
	if err := env.ctrl.mergeReports(ctx, client, job, 0); err != nil {
		t.Fatal(err)
	}
	wantCalls := []int64{0, 120, 240}
	if len(client.calls) != len(wantCalls) || client.calls[0] != 0 || client.calls[1] != 120 || client.calls[2] != 240 {
		t.Fatalf("unexpected offsets: %v", client.calls)
	}
	rows, err := env.store.ListJobMetrics(ctx, "j-inc", 0)
	if err != nil || len(rows) != 2 || rows[0].ReportIndex != 1 || rows[1].ReportIndex != 2 {
		t.Fatalf("stored rows: %+v err=%v", rows, err)
	}
}
