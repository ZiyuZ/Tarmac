package store

import (
	"context"
	"database/sql"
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
	if err != nil || len(current) != 0 {
		t.Fatalf("untagged reports must remain history only: %v %+v", err, current)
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
	if err = db.CreateJob(ctx, &model.Job{ID: "j", BatchID: "b", Name: "job", Command: []string{"true"},
		Status: model.JobStatusSucceeded, ExecutionID: "run", Attempt: 1}); err != nil {
		t.Fatal(err)
	}
	if err = db.InsertJobMetric(ctx, &model.JobMetric{JobID: "j", Message: "ready"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.Exec(dropNotificationArchive + `PRAGMA user_version = 1;
ALTER TABLE job_metrics DROP COLUMN config_json;
ALTER TABLE job_metrics DROP COLUMN conclusion;
DROP INDEX idx_job_metric_source;
ALTER TABLE nodes DROP COLUMN worker_url;
ALTER TABLE jobs DROP COLUMN clean_workspace;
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
	rows, err := db.ListCurrentJobReports(ctx, "j", 0, true)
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

// Simulate an intermediate version 1 build with source columns and an index.
// Neither timestamps nor a later change in job state may decide attribution.
func TestMetricMigrationOnlyTagsUnambiguousHistoryOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v1.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if err := s.CreateBatch(ctx, &model.Batch{ID: "b"}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id      string
		attempt int
		status  model.JobStatus
		exec    string
	}{
		{"single", 1, model.JobStatusFailed, "only"},
		{"retry", 2, model.JobStatusSucceeded, "second"},
		{"active", 1, model.JobStatusRunning, "live"},
		{"no-id", 1, model.JobStatusSucceeded, ""},
		{"no-attempt", 0, model.JobStatusSucceeded, "unknown"},
		{"mixed", 1, model.JobStatusSucceeded, "tagged"},
	} {
		j := &model.Job{ID: tc.id, BatchID: "b", Name: tc.id, Command: []string{"true"}, Attempt: tc.attempt,
			Status: tc.status, ExecutionID: tc.exec, StartedAt: 100}
		if err := s.CreateJob(ctx, j); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(`INSERT INTO job_metrics(job_id, execution_id, metrics_json, created_at)
			VALUES (?, NULL, '{"loss":0.5}', 90), (?, '', '{"loss":0.1}', 110)`, tc.id, tc.id); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.InsertJobMetric(ctx, &model.JobMetric{JobID: "mixed", ExecutionID: "tagged", ReportIndex: 7,
		Metrics: map[string]float64{"loss": 0.25}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(dropNotificationArchive + `PRAGMA user_version = 1;
ALTER TABLE job_metrics DROP COLUMN config_json;
ALTER TABLE job_metrics DROP COLUMN conclusion;
 INSERT INTO settings VALUES ('external_gpu_busy_mb','1024',1), ('external_gpu_busy_percent','65',1);`); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	for pass := 1; pass <= 2; pass++ {
		s, err = Open(path)
		if err != nil {
			t.Fatal(err)
		}
		var version int
		if err := s.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != currentSchemaVersion {
			t.Fatalf("schema version = %d, %v", version, err)
		}
		settings, err := s.GetSettings(ctx)
		if err != nil || len(settings) != 1 || settings["external_gpu_busy_percent"] != "65" {
			t.Fatalf("unexpected settings after migration: %v %v", settings, err)
		}
		one, err := s.ListCurrentJobReports(ctx, "single", 0, false)
		if err != nil || len(one) != 2 || one[0].ExecutionID != "only" || one[1].ExecutionID != "only" ||
			one[0].ReportIndex != 0 || one[1].ReportIndex != 0 {
			t.Fatalf("single execution on pass %d: %+v %v", pass, one, err)
		}
		for _, id := range []string{"retry", "active", "no-id", "no-attempt", "mixed"} {
			current, err := s.ListCurrentJobReports(ctx, id, 0, false)
			if err != nil {
				t.Fatal(err)
			}
			count := 2
			if id == "mixed" {
				count++
				if len(current) != 1 || current[0].ExecutionID != "tagged" || current[0].ReportIndex != 7 || current[0].Metrics["loss"] != 0.25 {
					t.Fatalf("unexpected tagged results on pass %d: %+v", pass, current)
				}
			} else if len(current) != 0 {
				t.Fatalf("unexpected attribution for %s on pass %d: %+v", id, pass, current)
			}
			history, err := s.ListJobReports(ctx, id, 0, true)
			if err != nil || len(history) != count || history[0].ExecutionID != "" || history[1].ExecutionID != "" ||
				history[0].Metrics["loss"] != 0.5 || history[1].Metrics["loss"] != 0.1 {
				t.Fatalf("history changed for %s: %+v %v", id, history, err)
			}
		}
		if pass == 1 {
			if _, err := s.db.Exec("UPDATE jobs SET status='succeeded' WHERE id='active'"); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMetricMigrationRollsBackOnValidationFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "broken-v1.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	// Missing unrelated table forces validation to fail after the migration.
	if _, err := s.db.Exec(dropNotificationArchive + `PRAGMA user_version=1;
ALTER TABLE job_metrics DROP COLUMN config_json;
ALTER TABLE job_metrics DROP COLUMN conclusion;
		DROP INDEX idx_job_metric_source;
		ALTER TABLE job_metrics DROP COLUMN report_index;
		DROP TABLE node_usage;
		INSERT INTO batches(id,created_at,updated_at) VALUES ('b',1,1);
		INSERT INTO jobs(id,batch_id,name,command_json,attempt,status,execution_id,created_at,updated_at)
		VALUES ('j','b','job','["true"]',1,'succeeded','first',1,1);
		INSERT INTO job_metrics(job_id,metrics_json,created_at) VALUES ('j','{"loss":0.1}',1)`); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if broken, err := Open(path); err == nil {
		broken.Close()
		t.Fatal("expected invalid schema")
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var version, added, tagged int
	if err := raw.QueryRow(`SELECT user_version,
		(SELECT COUNT(*) FROM pragma_table_info('job_metrics') WHERE name='report_index'),
		(SELECT COUNT(execution_id) FROM job_metrics) FROM pragma_user_version`).Scan(&version, &added, &tagged); err != nil {
		t.Fatal(err)
	}
	if version != 1 || added != 0 || tagged != 0 {
		t.Fatalf("partial migration version=%d added=%d tagged=%d", version, added, tagged)
	}
}

func TestV2UpgradePreservesResults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v2.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if err = db.CreateBatch(ctx, &model.Batch{ID: "b"}); err != nil {
		t.Fatal(err)
	}
	if err = db.CreateJob(ctx, &model.Job{ID: "j", BatchID: "b", Name: "run", Command: []string{"true"}, Status: model.JobStatusSucceeded, ExecutionID: "second", Attempt: 2}); err != nil {
		t.Fatal(err)
	}
	if _, err = db.db.Exec(dropNotificationArchive + `PRAGMA user_version=2;
 ALTER TABLE job_metrics DROP COLUMN config_json;
 ALTER TABLE job_metrics DROP COLUMN conclusion;
 INSERT INTO job_metrics(job_id,execution_id,report_index,metrics_json,created_at)
 VALUES ('j','first',1,'{"loss":1}',1),('j','second',1,'{"loss":0.2}',2)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.InsertJobMetric(ctx, &model.JobMetric{JobID: "j", ExecutionID: "second", ReportIndex: 2, Config: []byte("{}"), Conclusion: "ready"}); err != nil {
		t.Fatal(err)
	}
	rows, err := db.ListCurrentJobReports(ctx, "j", 0, true)
	if err != nil || len(rows) != 2 || rows[0].Metrics["loss"] != 0.2 || rows[0].Config != nil || string(rows[1].Config) != "{}" || rows[1].Conclusion != "ready" {
		t.Fatalf("after upgrade: %+v, %v", rows, err)
	}
}
