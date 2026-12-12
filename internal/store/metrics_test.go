package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestMetricAttemptsAndReplay(t *testing.T) {
	db := openTestStore(t)
	ctx := context.Background()
	if err := db.CreateBatch(ctx, &model.Batch{ID: "b"}); err != nil {
		t.Fatal(err)
	}
	job := &model.Job{ID: "j", BatchID: "b", Name: "train", Command: []string{"train"},
		ExecutionID: "second", Attempt: 2, Status: model.JobStatusRunning, StartedAt: 100}
	if err := db.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	step := 1.0
	add := func(exec string, index int, ts int64) {
		t.Helper()
		err := db.InsertJobMetric(ctx, &model.JobMetric{
			JobID: "j", ExecutionID: exec, ReportIndex: index, CreatedAt: ts,
			Step: &step, Metrics: map[string]float64{"loss": 0.4},
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	add("", 0, 90)
	add("", 0, 101)
	current, err := db.ListCurrentJobReports(ctx, "j", 0, false)
	if err != nil || len(current) != 1 || current[0].CreatedAt != 101 {
		t.Fatalf("legacy retry: %v %+v", err, current)
	}
	add("first", 1, 104)
	add("second", 1, 95)
	add("second", 1, 95) // replay after the controller loses its in-memory cursor
	add("second", 2, 95) // a real second report with the same timestamp and values
	all, err := db.ListJobMetrics(ctx, "j", 0)
	if err != nil || len(all) != 5 {
		t.Fatalf("history: %v (%d rows)", err, len(all))
	}
	current, err = db.ListCurrentJobReports(ctx, "j", 0, false)
	if err != nil || len(current) != 2 || current[0].ExecutionID != "second" || current[1].ReportIndex != 2 {
		t.Fatalf("current: %v %+v", err, current)
	}
	job.Status, job.ExecutionID, job.StartedAt = model.JobStatusQueued, "", 0
	if err := db.UpdateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	current, err = db.ListCurrentJobReports(ctx, "j", 0, true)
	if err != nil || len(current) != 0 {
		t.Fatalf("waiting for retry: %v %+v", err, current)
	}
}

func TestMetricSourceMigrationKeepsMessages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upgrade.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err = db.CreateBatch(ctx, &model.Batch{ID: "b"}); err != nil {
		t.Fatal(err)
	}
	if err = db.CreateJob(ctx, &model.Job{ID: "j", BatchID: "b", Name: "job", Command: []string{"true"}}); err != nil {
		t.Fatal(err)
	}
	if err = db.InsertJobMetric(ctx, &model.JobMetric{JobID: "j", Message: "ready"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.Exec(`DROP INDEX idx_job_metric_source;
ALTER TABLE job_metrics DROP COLUMN execution_id;
ALTER TABLE job_metrics DROP COLUMN report_index;
INSERT INTO job_metrics(job_id, message, metrics_json, created_at)
VALUES ('j', 'starting', 'null', 123), ('j', 'done', '', 124), ('j', '', '{}', 125);`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.ListJobReports(ctx, "j", 0, true)
	if err != nil || len(rows) != 3 || rows[0].Message != "ready" || rows[1].Message != "starting" || rows[2].Message != "done" {
		t.Fatalf("missing message after upgrade: %v, %v", rows, err)
	}
	metrics, err := db.ListJobMetrics(ctx, "j", 0)
	if err != nil || len(metrics) != 0 {
		t.Fatalf("empty metrics included after upgrade: %v, %v", metrics, err)
	}
	for range 2 {
		if err := db.InsertJobMetric(ctx, &model.JobMetric{JobID: "j", ExecutionID: "run", ReportIndex: 1, Message: "next"}); err != nil {
			t.Fatal(err)
		}
	}
	rows, err = db.ListJobReports(ctx, "j", rows[2].ID, true)
	if err != nil || len(rows) != 1 || rows[0].Message != "next" {
		t.Fatalf("replay after upgrade: %v, %v", rows, err)
	}
}
