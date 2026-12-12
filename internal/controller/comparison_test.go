package controller

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/results"
)

func TestBatchMetricsKeepPhaseAndCoordinates(t *testing.T) {
	env := setupTestController(t)
	ctx := t.Context()
	if err := env.store.CreateBatch(ctx, &model.Batch{ID: "b"}); err != nil {
		t.Fatal(err)
	}
	step := 42.0
	reports := []model.JobMetric{
		{Phase: "train", Metrics: map[string]float64{"loss": 0.5}},
		{Phase: " VAL ", Step: &step, Metrics: map[string]float64{"loss": 0.5, "epoch": 3}},
		{Phase: "train", Metrics: map[string]float64{"loss": 0.01, "val/loss": 0.42}},
		{Phase: "test", Metrics: map[string]float64{"loss": 0.2}},
		{Phase: "summary", Metrics: map[string]float64{"loss": 0.3}},
	}
	for _, name := range []string{"A", "B"} {
		job := &model.Job{ID: name, BatchID: "b", Name: name, Command: []string{"true"}, Status: model.JobStatusSucceeded, Attempt: 1, ExecutionID: "run-" + name}
		if err := env.store.CreateJob(ctx, job); err != nil {
			t.Fatal(err)
		}
		for i, m := range reports {
			if name == "B" {
				m = reports[len(reports)-1-i]
			}
			m.JobID = name
			m.ExecutionID = job.ExecutionID
			m.ReportIndex = i + 1
			if err := env.store.InsertJobMetric(ctx, &m); err != nil {
				t.Fatal(err)
			}
		}
	}
	code, data := doJSONReq(t, "GET", env.baseURL+"/api/batches/b/metrics-summary", nil)
	var batch results.Batch
	if code != http.StatusOK || json.Unmarshal(data, &batch) != nil || len(batch.Rows) != 2 {
		t.Fatalf("summary: %d %s", code, data)
	}
	// A and B report the same measurements in reverse order. The last
	// value for each metric wins, even when it is worse than the best.
	wantLoss := map[string]float64{"A": 0.01, "B": 0.5}
	for _, row := range batch.Rows {
		val := row.PhaseMetrics["val"]["loss"]
		if val.Value != 0.5 || val.Epoch == nil || *val.Epoch != 3 || val.Step == nil || *val.Step != step || row.PhaseMetrics["train"]["loss"].Value != wantLoss[row.JobID] {
			t.Fatalf("training and validation were mixed: %+v", row)
		}
		if len(row.PhaseMetrics["val"]) != 1 || row.PhaseMetrics["train"]["val/loss"].Value != 0.42 {
			t.Fatalf("expected exact metric names without epoch: %+v", row.PhaseMetrics)
		}
		if row.PhaseMetrics["test"]["loss"].Value != 0.2 || row.PhaseMetrics["summary"]["loss"].Value != 0.3 {
			t.Fatalf("summary overwrote test metrics: %+v", row)
		}
	}
}
