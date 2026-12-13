package controller

import (
	"context"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/transport"
)

func TestProgressIgnoresActivityAndRepeatedPositions(t *testing.T) {
	var cursor metricCursor
	var p model.JobProgress
	one, two, ten, half := 1., 2., 10., 50.
	epoch := func(n float64) map[string]float64 { return map[string]float64{"epoch": n} }
	for i, tc := range []struct {
		entry model.WorkerMetricEntry
		want  int64
	}{
		{model.WorkerMetricEntry{Timestamp: 10, Message: "loading"}, 0},
		{model.WorkerMetricEntry{Timestamp: 15, Metrics: map[string]float64{"loss": .2}}, 0},
		{model.WorkerMetricEntry{Timestamp: 16, Metrics: map[string]float64{"Epoch": 2, "step": 4, "global_step": 44}}, 0},
		{model.WorkerMetricEntry{Timestamp: 20, Step: &one, Percent: &ten}, 20},
		{model.WorkerMetricEntry{Timestamp: 30, Step: &two, Percent: &ten}, 30},
		{model.WorkerMetricEntry{Timestamp: 40, Step: &one, Percent: &ten}, 30},
		{model.WorkerMetricEntry{Timestamp: 50, Step: &two, Message: "still here"}, 30},
		{model.WorkerMetricEntry{Timestamp: 60, Percent: &half}, 60},
		{model.WorkerMetricEntry{Timestamp: 70, Percent: &half}, 60},
		{model.WorkerMetricEntry{Timestamp: 80, Phase: "val", Step: &one}, 80},
		{model.WorkerMetricEntry{Timestamp: 90, Phase: "train", Step: &two}, 80},
		{model.WorkerMetricEntry{Timestamp: 100, Phase: " VAL ", Step: &one}, 80},
		{model.WorkerMetricEntry{Timestamp: 110, Phase: "val", Step: &two}, 110},
		{model.WorkerMetricEntry{Timestamp: 120, Metrics: epoch(1)}, 120},
		{model.WorkerMetricEntry{Timestamp: 130, Metrics: epoch(1), Step: &ten}, 130},
		{model.WorkerMetricEntry{Timestamp: 140, Metrics: epoch(2), Step: &one}, 140},
		{model.WorkerMetricEntry{Timestamp: 150, Metrics: epoch(2), Step: &two}, 150},
		{model.WorkerMetricEntry{Timestamp: 160, Metrics: epoch(1), Step: &ten}, 150},
		{model.WorkerMetricEntry{Timestamp: 170, Metrics: epoch(2), Step: &two}, 150},
		{model.WorkerMetricEntry{Timestamp: 180, Message: "checking"}, 150},
	} {
		cursor.mergeProgress(&p, tc.entry)
		if p.AdvancedAt != tc.want || p.UpdatedAt != tc.entry.Timestamp {
			t.Fatalf("sample %d: got %+v, want last progress %d", i, p, tc.want)
		}
	}
	if p.Label != "" {
		t.Fatalf("metrics or messages set a label: %+v", p)
	}
}

type progressClient struct {
	transport.WorkerClient
	reports []model.WorkerMetricEntry
}

func (c progressClient) Metrics(context.Context, string) ([]model.WorkerMetricEntry, error) {
	return c.reports, nil
}

func TestProgressPersistsPerExecutionAndReplays(t *testing.T) {
	env := setupTestController(t)
	ctx := t.Context()
	if err := env.store.CreateBatch(ctx, &model.Batch{ID: "b"}); err != nil {
		t.Fatal(err)
	}
	job := &model.Job{ID: "j", BatchID: "b", Name: "test", Command: []string{"true"},
		Status: model.JobStatusRunning, ExecutionID: "first", Attempt: 1}
	if err := env.store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	var client progressClient
	sample := func(ts int64, phase string, epoch float64) {
		client.reports = append(client.reports, model.WorkerMetricEntry{
			Timestamp: ts, Phase: phase, Metrics: map[string]float64{"epoch": epoch},
		})
	}
	merge := func(c *Controller, want, interval int64) {
		t.Helper()
		if err := c.mergeReports(ctx, client, job, 0); err != nil {
			t.Fatal(err)
		}
		stored, err := env.store.GetJob(ctx, job.ID)
		if err != nil {
			t.Fatal(err)
		}
		p := stored.Progress
		if p == nil || p.AdvancedAt != want || p.IntervalSec != interval {
			t.Fatalf("stored progress = %+v, want timestamp %d interval %d", p, want, interval)
		}
		job = stored
	}
	sample(100, "train", 1)
	sample(200, "val", 1)
	sample(280, "train", 2)
	merge(env.ctrl, 280, 180)
	sample(400, "val", 1)
	sample(460, "train", 2)
	merge(env.ctrl, 280, 180)
	restarted := New(env.ctrl.cfg, env.store, nil, nil, nil)
	defer restarted.notify.Close()
	merge(restarted, 280, 180)
	sample(500, "train", 3)
	merge(restarted, 500, 190)

	job.ExecutionID = "retry"
	job.Progress = nil
	client.reports = nil
	sample(600, "train", 1)
	merge(restarted, 600, 0)
}

func TestProgressLabelIsIndependentOfMetricsAndMessages(t *testing.T) {
	var cursor metricCursor
	var p model.JobProgress
	step, percent := 12., 60.
	cursor.mergeProgress(&p, model.WorkerMetricEntry{Timestamp: 1, Label: "Training"})
	cursor.mergeProgress(&p, model.WorkerMetricEntry{Timestamp: 2, Step: &step, Metrics: map[string]float64{"epoch": 1}})
	cursor.mergeProgress(&p, model.WorkerMetricEntry{Timestamp: 3, Percent: &percent})
	cursor.mergeProgress(&p, model.WorkerMetricEntry{Timestamp: 4, Message: "Saved checkpoint"})
	if p.Label != "Training" || p.AdvancedAt != 3 {
		t.Fatalf("unexpected label or advancement: %+v", p)
	}
	cursor.mergeProgress(&p, model.WorkerMetricEntry{Timestamp: 5, Label: "Validating"})
	if p.Label != "Validating" || p.Percent == nil || *p.Percent != percent || p.AdvancedAt != 3 || p.UpdatedAt != 5 {
		t.Fatalf("label change affected numeric progress: %+v", p)
	}
}
