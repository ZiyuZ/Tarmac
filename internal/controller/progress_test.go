package controller

import (
	"context"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/transport"
)

func stageSample(ts int64, stage string, current, total int64) model.WorkerMetricEntry {
	s := &model.StageProgress{Stage: stage, Current: &current}
	if total > 0 {
		s.Total = &total
	}
	return model.WorkerMetricEntry{Timestamp: ts, StageProgress: s}
}

func TestStageVisitsAndResume(t *testing.T) {
	var c metricCursor
	p := &model.JobProgress{}
	check := func(e model.WorkerMetricEntry, index int, advanced, interval, eta int64, percent float64) {
		t.Helper()
		c.mergeProgress(p, e)
		if p.StageIndex != index || p.AdvancedAt != advanced || p.IntervalSec != interval || p.StageETASeconds != eta || p.UpdatedAt != e.Timestamp || (percent < 0) != (p.Percent == nil) || p.Percent != nil && *p.Percent != percent {
			t.Fatalf("at %d: %+v", e.Timestamp, p)
		}
	}
	check(model.WorkerMetricEntry{Timestamp: 1, Step: new(20.), Metrics: map[string]float64{"epoch": 5}}, 0, 0, 0, 0, -1)
	check(stageSample(10, "Epoch 3/10", 60, 100), 1, 10, 0, 0, 60)
	check(stageSample(20, "Epoch 3/10", 70, 100), 1, 20, 10, 30, 70)
	check(model.WorkerMetricEntry{Timestamp: 21, Phase: "val", Step: new(123.), Metrics: map[string]float64{"epoch": 3.25}}, 1, 20, 10, 30, 70)
	check(stageSample(22, "val", 0, 10), 2, 22, 0, 0, 0)
	check(stageSample(25, "val", 10, 10), 2, 25, 3, 0, 100)
	if p.Stalled(1000) {
		t.Fatal("a finished stage cannot stall")
	}
	check(stageSample(30, "Epoch 3/10", 70, 100), 3, 30, 0, 0, 70)
	check(stageSample(31, "val", 0, 10), 4, 31, 0, 0, 0)
	check(stageSample(32, "val", 1, 10), 4, 32, 1, 9, 10)
	check(stageSample(80, "val", 1, 10), 4, 32, 1, 9, 10)
	check(model.WorkerMetricEntry{Timestamp: 90, Message: "alive"}, 4, 32, 1, 9, 10)
	if !p.Stalled(332) {
		t.Fatal("updates hid a stall")
	}
	check(stageSample(400, "val", 0, 10), 5, 400, 0, 0, 0)
	check(stageSample(401, "val", 0, 10), 5, 400, 0, 0, 0)
	check(stageSample(410, "Epoch 4/10", 0, 10), 6, 410, 0, 0, 0)
	check(stageSample(420, "export", 100, 0), 7, 420, 0, 0, -1)
	check(stageSample(430, "export", 75, 0), 7, 420, 0, 0, -1)
	check(stageSample(440, "export", 99999999, 100000000), 7, 440, 20, 1, 99.9999)
}

type progressClient struct {
	transport.WorkerClient
	reports []model.WorkerMetricEntry
}

func (c progressClient) Metrics(context.Context, string) ([]model.WorkerMetricEntry, error) {
	return c.reports, nil
}

func TestStageReplayAndExecutionIsolation(t *testing.T) {
	env := setupTestController(t)
	ctx := t.Context()
	if err := env.store.CreateBatch(ctx, &model.Batch{ID: "b"}); err != nil {
		t.Fatal(err)
	}
	job := &model.Job{ID: "j", BatchID: "b", Name: "test", Command: []string{"true"}, Status: model.JobStatusRunning, ExecutionID: "first", Attempt: 1}
	if err := env.store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	var client progressClient
	now := model.NowUnix()
	client.reports = []model.WorkerMetricEntry{
		stageSample(now-20, "val", 1, 1), stageSample(now-19, "train", 10, 100), stageSample(now-15, "val", 0, 10),
		{Timestamp: now - 10, Phase: "val", Metrics: map[string]float64{"ap": 0.5}},
		{Timestamp: now - 8, Metrics: map[string]float64{"loss": 0.1}},
		stageSample(now-5, "val", 5, 10),
	}
	merge := func(c *Controller, index int, eta int64) {
		t.Helper()
		if err := c.mergeReports(ctx, client, job, 0); err != nil {
			t.Fatal(err)
		}
		stored, err := env.store.GetJob(ctx, job.ID)
		if err != nil {
			t.Fatal(err)
		}
		p := stored.Progress
		if stored.Status != model.JobStatusRunning || p == nil || p.StageIndex != index || p.StageETASeconds != eta {
			t.Fatalf("stored progress %+v", p)
		}
		job = stored
	}
	merge(env.ctrl, 3, 10)
	restarted := New(env.ctrl.cfg, env.store, nil, nil, nil)
	defer restarted.notify.Close()
	merge(restarted, 3, 10)
	client.reports = append(client.reports, stageSample(now, "val", 10, 10))
	merge(restarted, 3, 0)
	rows, err := env.store.ListJobMetrics(ctx, job.ID, 0)
	if err != nil || len(rows) != 2 || rows[0].Phase != "val" || rows[1].Phase != "train" {
		t.Fatalf("%+v %v", rows, err)
	}
	job.ExecutionID = "retry"
	job.Progress = nil
	client.reports = []model.WorkerMetricEntry{stageSample(now, "train", 33, 100)}
	merge(restarted, 1, 0)
}
