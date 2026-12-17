package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/results"
	"github.com/ZiyuZ/Tarmac/internal/transport"
)

func TestRetryMetricsEndToEnd(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 unavailable")
	}
	env := setupTestController(t)
	registerAndStartLocalNode(t, env)
	script := `from tarmac import job
marker = job.output_dir / "retried"
if not marker.exists():
    marker.touch()
    assert job.message("first")
    assert job.metrics({"loss": 0.8}, step=1)
    assert job.result({"old_score": 0.1})
    raise SystemExit(1)
assert job.message("second")
assert job.metrics({"loss": 0.2}, step=1)
`
	code, data := doJSONReq(t, "POST", env.baseURL+"/api/jobs", map[string]any{
		"batch_id": "retry", "name": "train", "inject_python": true, "command": []string{py, "-c", script}, "max_retries": 1, "gpus": 0,
	})
	var job model.Job
	if code != http.StatusCreated || json.Unmarshal(data, &job) != nil {
		t.Fatalf("submit: %d %s", code, data)
	}
	url := env.baseURL + "/api/jobs/" + job.ID
	for deadline := time.Now().Add(6 * time.Second); !job.Status.IsTerminal() && time.Now().Before(deadline); {
		time.Sleep(30 * time.Millisecond)
		code, data = doJSONReq(t, "GET", url, nil)
		if code != http.StatusOK || json.Unmarshal(data, &job) != nil {
			t.Fatalf("job: %d %s", code, data)
		}
	}
	if job.Status != model.JobStatusSucceeded || job.Attempt != 2 {
		_, logs := doJSONReq(t, "GET", url+"/logs", nil)
		t.Fatalf("expected success on retry: %+v logs: %s", job, logs)
	}
	reports := func(query string, count int) []model.JobMetric {
		t.Helper()
		code, data := doJSONReq(t, "GET", url+"/metrics"+query, nil)
		var rows []model.JobMetric
		if code != http.StatusOK || json.Unmarshal(data, &rows) != nil || len(rows) != count {
			t.Fatalf("metrics %s: %d %s", query, code, data)
		}
		return rows
	}
	reports("", 1)
	if status, _ := doJSONReq(t, "GET", url+"/metrics?attempt=invalid", nil); status != http.StatusBadRequest {
		t.Fatal("invalid scope accepted")
	}
	history := reports("?attempt=all", 3)
	if history[0].ExecutionID == "" || history[0].ExecutionID == job.ExecutionID || history[0].Metrics["loss"] != 0.8 || history[2].ExecutionID != job.ExecutionID {
		t.Fatalf("expected both attempts: %+v", history)
	}
	attempts, err := env.store.ListJobAttempts(t.Context(), job.ID)
	if err != nil || len(attempts) != 2 {
		t.Fatalf("expected both outcomes: %+v, %v", attempts, err)
	}
	first, last := attempts[0], attempts[1]
	if first.Attempt != 1 || first.ExecutionID != history[0].ExecutionID || first.Status != model.JobStatusFailed ||
		first.FailureReason != "exit 1" || first.ExitCode == nil || *first.ExitCode != 1 || first.AssignedNode == "" ||
		last.Attempt != 2 || last.ExecutionID != job.ExecutionID || last.Status != model.JobStatusSucceeded ||
		last.FailureReason != "" || last.ExitCode == nil || *last.ExitCode != 0 {
		t.Fatalf("incorrect execution history: %+v", attempts)
	}
	reports("?attempt=all&include_messages=1", 5)
	reports("?attempt=current", 1)
	current := reports("?attempt=current&include_messages=1", 2)
	if current[0].Message != "second" || current[1].ID != history[2].ID || current[1].Metrics["loss"] != 0.2 {
		t.Fatalf("wrong current reports: %+v", current)
	}
	reports(fmt.Sprintf("?attempt=current&after_id=%d", current[0].ID), 1)
	reports(fmt.Sprintf("?attempt=current&after_id=%d", current[1].ID), 0)
	code, data = doJSONReq(t, "GET", env.baseURL+"/api/batches/retry/metrics-summary", nil)
	var summary results.Batch
	if code != http.StatusOK || json.Unmarshal(data, &summary) != nil || len(summary.Rows) != 1 ||
		len(summary.Rows[0].PhaseMetrics) != 1 || summary.Rows[0].PhaseMetrics["train"]["loss"].Value != 0.2 {
		t.Fatalf("batch summary: %d %s", code, data)
	}
}

func TestCompletedReportsReplayAfterWriteFailure(t *testing.T) {
	env := setupTestController(t)
	ctx := t.Context()
	if err := env.store.CreateBatch(ctx, &model.Batch{ID: "b"}); err != nil {
		t.Fatal(err)
	}
	job := &model.Job{ID: "j", BatchID: "b", Name: "train", Command: []string{"true"},
		Status: model.JobStatusRunning, ExecutionID: "run", Attempt: 1}
	if err := env.store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	var completed, acked atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/metrics/run":
			if !completed.Load() {
				fmt.Fprint(w, `[{"message":"start"},{"stage":"train","current":1,"total":2}]`)
				return
			}
			fmt.Fprint(w, `[{"message":"start"},{"stage":"train","current":1,"total":2},{"step":1,"metrics":{"loss":0.2}}]`)
		case "/ack/run":
			acked.Store(true)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	wc := transport.NewHTTPWorkerClient(server.URL, "tok", nil)
	ex := model.WorkerExecSummary{ExecutionID: "run", JobID: "j"}
	env.ctrl.reconcileRunningExec(ctx, wc, ex, 0)
	// Restart between polls, losing the in-memory cursor.
	restarted := New(env.ctrl.cfg, env.store, nil, nil, nil)
	defer restarted.notify.Close()
	completed.Store(true)
	code := 0
	ex.ExitCode = &code
	if _, err := env.store.DB().Exec(`CREATE TRIGGER fail_metric BEFORE INSERT ON job_metrics
		WHEN NEW.report_index = 3 BEGIN SELECT RAISE(FAIL, 'simulated write error'); END`); err != nil {
		t.Fatal(err)
	}
	restarted.reconcileCompletedExec(ctx, wc, ex, 0)
	rows, err := env.store.ListJobReports(ctx, "j", 0, true)
	if err != nil || len(rows) != 1 || acked.Load() {
		t.Fatalf("expected partial write without ack: %+v, %v, acked=%v", rows, err, acked.Load())
	}
	if _, err := env.store.DB().Exec("DROP TRIGGER fail_metric"); err != nil {
		t.Fatal(err)
	}
	restarted.reconcileCompletedExec(ctx, wc, ex, 0)
	rows, err = env.store.ListJobReports(ctx, "j", 0, true)
	if err != nil || len(rows) != 2 || rows[0].ReportIndex != 1 || rows[1].ReportIndex != 3 || !acked.Load() {
		t.Fatalf("expected exactly one copy of each report: %+v, %v, acked=%v", rows, err, acked.Load())
	}
	got, err := env.store.GetJob(ctx, "j")
	if err != nil || got.Status != model.JobStatusSucceeded || got.Progress == nil || got.Progress.Percent == nil ||
		*got.Progress.Percent != 50 || got.Progress.Stage != "train" || rows[1].Metrics["loss"] != 0.2 {
		t.Fatalf("merged progress: %+v, %v", got, err)
	}
}
