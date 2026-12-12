package controller

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/notify"
	"github.com/ZiyuZ/Tarmac/internal/results"
	"github.com/ZiyuZ/Tarmac/internal/store"
	"github.com/ZiyuZ/Tarmac/internal/syncer"
	"github.com/ZiyuZ/Tarmac/internal/transport"
	"github.com/ZiyuZ/Tarmac/internal/worker"
)

type testEnv struct {
	ctrl      *Controller
	baseURL   string
	store     *store.Store
	workerDir string
	ctrlDir   string
}

func setupTestController(t *testing.T) *testEnv {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())

	workerDir := t.TempDir()
	ctrlDir := t.TempDir()

	// Create a fake nvidia-smi reporting 1 free GPU and 1 externally busy GPU.
	fakeSMI := filepath.Join(workerDir, "nvidia-smi")
	smiScript := `#!/bin/sh
echo "0, GPU-free-0000, NVIDIA RTX 4090, 24564, 24400, 164, 0"
echo "1, GPU-busy-1111, NVIDIA RTX 4090, 24564, 4564, 20000, 90"
`
	if err := os.WriteFile(fakeSMI, []byte(smiScript), 0o755); err != nil {
		t.Fatal(err)
	}

	st, err := store.Open(filepath.Join(ctrlDir, "tarmac.db"))
	if err != nil {
		t.Fatal(err)
	}

	var workerSrv *worker.Server
	tm := transport.NewManager(transport.ManagerConfig{
		LocalLauncher: func(lCtx context.Context, node *model.Node) (string, func() error, error) {
			srv, err := worker.NewServer(worker.Config{
				ListenAddr:        "127.0.0.1:0",
				Token:             node.Token,
				DataDir:           node.DataDir,
				NvidiaSMI:         fakeSMI,
				CancelGracePeriod: 200 * time.Millisecond,
			})
			if err != nil {
				return "", nil, err
			}
			workerSrv = srv
			wCtx, wCancel := context.WithCancel(ctx)
			go func() { _ = srv.Start(wCtx) }()

			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				addr := srv.ListenAddr()
				if addr != "" && !strings.HasSuffix(addr, ":0") {
					return "http://" + addr, func() error { wCancel(); return nil }, nil
				}
				time.Sleep(10 * time.Millisecond)
			}
			wCancel()
			return "", nil, fmt.Errorf("worker bind timeout")
		},
	})

	ctrl := New(Config{
		ListenAddr:   "127.0.0.1:0",
		DataDir:      ctrlDir,
		PollInterval: 40 * time.Millisecond,
	}, st, tm, syncer.New(""), notify.NewEngine(st, nil))

	errCh := make(chan error, 1)
	go func() { errCh <- ctrl.Start(ctx) }()

	var baseURL string
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		addr := ctrl.ListenAddr()
		if addr != "" && !strings.HasSuffix(addr, ":0") {
			baseURL = "http://" + addr
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if baseURL == "" {
		cancel()
		t.Fatalf("controller failed to bind")
	}

	t.Cleanup(func() {
		cancel()
		<-errCh
		_ = workerSrv
		_ = st.Close()
	})

	return &testEnv{
		ctrl:      ctrl,
		baseURL:   baseURL,
		store:     st,
		workerDir: workerDir,
		ctrlDir:   ctrlDir,
	}
}

func doJSONReq(t *testing.T, method, url string, body any) (int, []byte) {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, r)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Do(%s %s): %v", method, url, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, data
}

func registerAndStartLocalNode(t *testing.T, env *testEnv) {
	t.Helper()
	code, data := doJSONReq(t, "POST", env.baseURL+"/api/nodes", map[string]any{
		"id":         "local",
		"kind":       "local",
		"work_root":  env.workerDir,
		"data_dir":   env.workerDir,
		"is_default": true,
	})
	if code != http.StatusCreated {
		t.Fatalf("create node: %d %s", code, string(data))
	}
	code, data = doJSONReq(t, "POST", env.baseURL+"/api/nodes/local/start", nil)
	if code != http.StatusOK {
		t.Fatalf("start node: %d %s", code, string(data))
	}
}

func TestEndToEndBatchDependenciesArtifactsMetricsAndSSE(t *testing.T) {
	env := setupTestController(t)
	registerAndStartLocalNode(t, env)

	// Subscribe to /api/events SSE stream.
	sseCtx, sseCancel := context.WithCancel(context.Background())
	defer sseCancel()
	sseReq, _ := http.NewRequestWithContext(sseCtx, "GET", env.baseURL+"/api/events", nil)
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatal(err)
	}
	defer sseResp.Body.Close()

	sseEvents := make(chan string, 32)
	go func() {
		sc := bufio.NewScanner(sseResp.Body)
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, "event: ") {
				sseEvents <- strings.TrimPrefix(line, "event: ")
			}
		}
	}()

	step1Cmd := `mkdir -p "$TARMAC_ARTIFACTS_DIR"
echo "hello-artifact" > "$TARMAC_ARTIFACTS_DIR/out.txt"
`
	if _, err := exec.LookPath("python3"); err == nil {
		step1Cmd += `python3 -c 'import os, urllib.request; req = urllib.request.Request(os.environ["TARMAC_REPORT_URL"], data=b"{\"step\": 1, \"percent\": 100, \"metrics\": {\"acc\": 0.95}}", headers={"Content-Type": "application/json"}); urllib.request.urlopen(req).read()'` + "\n"
	}

	code, body := doJSONReq(t, "POST", env.baseURL+"/api/batches/submit", map[string]any{
		"batch_id": "e2e-batch",
		"jobs": []map[string]any{
			{
				"name":    "step1",
				"command": []string{step1Cmd},
				"gpus":    1,
			},
			{
				"name":       "step2",
				"command":    []string{"echo step2-ok"},
				"gpus":       0,
				"depends_on": []string{"step1"},
			},
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("submit batch: %d %s", code, string(body))
	}

	// Wait for both jobs to succeed.
	var step1ID string
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		c, b := doJSONReq(t, "GET", env.baseURL+"/api/jobs?batch_id=e2e-batch", nil)
		if c == http.StatusOK {
			var jobs []*model.Job
			_ = json.Unmarshal(b, &jobs)
			if len(jobs) == 2 {
				allDone := true
				for _, j := range jobs {
					if j.Name == "step1" {
						step1ID = j.ID
					}
					if j.Status != model.JobStatusSucceeded {
						allDone = false
					}
				}
				if allDone {
					goto verified
				}
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("jobs did not both succeed within timeout")

verified:
	// Verify step1 used GPU-free-0000 (not GPU-busy-1111) and collected artifact out.txt.
	_, jb := doJSONReq(t, "GET", env.baseURL+"/api/jobs/"+step1ID, nil)
	var step1 model.Job
	_ = json.Unmarshal(jb, &step1)
	if len(step1.AssignedGPUs) != 1 || step1.AssignedGPUs[0] != "GPU-free-0000" {
		t.Fatalf("expected GPU-free-0000, got %v", step1.AssignedGPUs)
	}
	if len(step1.Artifacts) != 1 || step1.Artifacts[0].Path != "out.txt" {
		t.Fatalf("expected collected artifact out.txt, got %+v", step1.Artifacts)
	}
	if step1.SyncSummary == nil || !step1.SyncSummary.SkippedLocal {
		t.Fatalf("expected SyncSummary.SkippedLocal=true for local node, got %+v", step1.SyncSummary)
	}
	collectedPath := filepath.Join(env.ctrlDir, "artifacts", "e2e-batch", step1ID, "out.txt")
	if b, err := os.ReadFile(collectedPath); err != nil || strings.TrimSpace(string(b)) != "hello-artifact" {
		t.Fatalf("unexpected collected file %s: err=%v content=%q", collectedPath, err, string(b))
	}

	// Verify metrics persisted if python3 was available.
	if _, err := exec.LookPath("python3"); err == nil {
		_, mb := doJSONReq(t, "GET", env.baseURL+"/api/jobs/"+step1ID+"/metrics", nil)
		var metrics []model.JobMetric
		_ = json.Unmarshal(mb, &metrics)
		if len(metrics) != 1 || metrics[0].Metrics["acc"] != 0.95 {
			t.Fatalf("unexpected metrics: %+v", metrics)
		}
	}

	// Verify SSE received job_updated events.
	select {
	case ev := <-sseEvents:
		if ev == "" {
			t.Fatalf("expected non-empty SSE event")
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("did not receive any SSE events")
	}
}

func TestRetryFailureAndDownstreamBlock(t *testing.T) {
	env := setupTestController(t)
	registerAndStartLocalNode(t, env)

	code, body := doJSONReq(t, "POST", env.baseURL+"/api/batches/submit", map[string]any{
		"batch_id": "retry-batch",
		"jobs": []map[string]any{
			{
				"name":        "flaky",
				"command":     []string{"exit 2"},
				"gpus":        0,
				"max_retries": 1,
			},
			{
				"name":       "downstream",
				"command":    []string{"echo never"},
				"gpus":       0,
				"depends_on": []string{"flaky"},
			},
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("submit: %d %s", code, string(body))
	}

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		_, b := doJSONReq(t, "GET", env.baseURL+"/api/jobs?batch_id=retry-batch", nil)
		var jobs []*model.Job
		_ = json.Unmarshal(b, &jobs)
		var flaky, down *model.Job
		for _, j := range jobs {
			if j.Name == "flaky" {
				flaky = j
			} else if j.Name == "downstream" {
				down = j
			}
		}
		if flaky != nil && down != nil && flaky.Status == model.JobStatusFailed && down.Status == model.JobStatusBlocked {
			if flaky.Attempt != 2 {
				t.Fatalf("expected flaky Attempt=2 (1 initial + 1 retry), got %d", flaky.Attempt)
			}
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("expected flaky=failed and downstream=blocked")
}

func TestCycleRejectionCancelAndPriority(t *testing.T) {
	env := setupTestController(t)
	registerAndStartLocalNode(t, env)

	// Cycle rejection -> 400.
	code, _ := doJSONReq(t, "POST", env.baseURL+"/api/batches/submit", map[string]any{
		"batch_id": "cycle-batch",
		"jobs": []map[string]any{
			{"name": "A", "command": []string{"true"}, "depends_on": []string{"B"}},
			{"name": "B", "command": []string{"true"}, "depends_on": []string{"A"}},
		},
	})
	if code != http.StatusBadRequest {
		t.Fatalf("expected 400 for cyclic batch, got %d", code)
	}

	// Create sleeping job, update priority, wait for running, then cancel.
	code, body := doJSONReq(t, "POST", env.baseURL+"/api/jobs", map[string]any{
		"batch_id": "cancel-batch",
		"name":     "sleeper",
		"command":  []string{"sleep 30"},
		"gpus":     0,
	})
	if code != http.StatusCreated {
		t.Fatalf("create job: %d %s", code, string(body))
	}
	var job model.Job
	_ = json.Unmarshal(body, &job)

	pCode, _ := doJSONReq(t, "POST", env.baseURL+"/api/jobs/"+job.ID+"/priority", map[string]int{"priority": 99})
	if pCode != http.StatusOK {
		t.Fatalf("priority update: %d", pCode)
	}

	// Wait until running.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_, b := doJSONReq(t, "GET", env.baseURL+"/api/jobs/"+job.ID, nil)
		_ = json.Unmarshal(b, &job)
		if job.Status == model.JobStatusRunning {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if job.Status != model.JobStatusRunning {
		t.Fatalf("expected job running, got %s", job.Status)
	}

	cCode, _ := doJSONReq(t, "POST", env.baseURL+"/api/jobs/"+job.ID+"/cancel", nil)
	if cCode != http.StatusAccepted {
		t.Fatalf("expected 202 from cancel, got %d", cCode)
	}

	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_, b := doJSONReq(t, "GET", env.baseURL+"/api/jobs/"+job.ID, nil)
		_ = json.Unmarshal(b, &job)
		if job.Status == model.JobStatusCancelled {
			attempts, err := env.store.ListJobAttempts(t.Context(), job.ID)
			if err != nil || len(attempts) != 1 || attempts[0].Status != model.JobStatusCancelled || attempts[0].ExecutionID != job.ExecutionID {
				t.Fatalf("missing cancelled execution: %+v, %v", attempts, err)
			}
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("expected job cancelled, got %s", job.Status)
}

func TestNotifiersRequireTargetAndNotificationsAPI(t *testing.T) {
	env := setupTestController(t)

	// Empty notifications returns [] (not null).
	code, data := doJSONReq(t, "GET", env.baseURL+"/api/notifications", nil)
	if code != http.StatusOK || strings.TrimSpace(string(data)) != "[]" {
		t.Fatalf("expected 200 [], got %d %s", code, string(data))
	}

	// A notifier's target requirement survives a round trip through the API.
	code, data = doJSONReq(t, "POST", env.baseURL+"/api/notifiers", map[string]any{
		"name":    "local-cmd",
		"kind":    "command",
		"enabled": true,
		"config": map[string]any{
			"command_template": "echo {{.Message}}",
			"require_target":   true,
		},
	})
	if code != http.StatusOK {
		t.Fatalf("upsert notifier: %d %s", code, string(data))
	}

	code, data = doJSONReq(t, "GET", env.baseURL+"/api/notifiers", nil)
	if code != http.StatusOK {
		t.Fatalf("list notifiers: %d %s", code, string(data))
	}
	var notifiers []*model.Notifier
	if err := json.Unmarshal(data, &notifiers); err != nil || len(notifiers) != 1 || !notifiers[0].Config.RequireTarget {
		t.Fatalf("unexpected notifiers: %s (err=%v)", string(data), err)
	}

	// Insert two notification logs and verify GET /api/notifications?limit=1 returns the newest.
	ctx := context.Background()
	_ = env.store.InsertNotificationLog(ctx, &model.NotificationLog{
		BatchID: "b1", NotifierName: "local-cmd", EventType: "job_done", Status: "sent", Payload: "first",
	})
	_ = env.store.InsertNotificationLog(ctx, &model.NotificationLog{
		BatchID: "b1", NotifierName: "local-cmd", EventType: "batch_summary", Status: "sent", Payload: "second",
	})

	code, data = doJSONReq(t, "GET", env.baseURL+"/api/notifications?limit=1", nil)
	if code != http.StatusOK {
		t.Fatalf("list notifications: %d %s", code, string(data))
	}
	var logs []*model.NotificationLog
	if err := json.Unmarshal(data, &logs); err != nil || len(logs) != 1 || logs[0].Payload != "second" {
		t.Fatalf("unexpected notifications: %s (err=%v)", string(data), err)
	}
}

func TestNodeUsageAPI(t *testing.T) {
	env := setupTestController(t)
	registerAndStartLocalNode(t, env)

	// Wait for at least one node_usage sample to be recorded by the poll loop.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		code, data := doJSONReq(t, "GET", env.baseURL+"/api/nodes/local/usage?hours=1", nil)
		if code == http.StatusOK {
			var usage []*model.NodeUsage
			if err := json.Unmarshal(data, &usage); err == nil && len(usage) >= 1 {
				if usage[0].VRAMTotalMB != 49128 || usage[0].VRAMUsedMB != 20164 {
					t.Fatalf("unexpected GPU VRAM totals in usage: %+v", usage[0])
				}
				return
			}
		}
		time.Sleep(40 * time.Millisecond)
	}
	t.Fatalf("expected at least 1 node_usage sample for local node")
}

func TestCompletedJobLogsAndFilesAfterWorkerStop(t *testing.T) {
	env := setupTestController(t)
	registerAndStartLocalNode(t, env)

	code, body := doJSONReq(t, "POST", env.baseURL+"/api/jobs", map[string]any{
		"batch_id": "offline-b1",
		"name":     "persist-test",
		"command":  []string{`echo "persisted-log-line" && mkdir -p "$TARMAC_ARTIFACTS_DIR" && echo "persisted-art" > "$TARMAC_ARTIFACTS_DIR/out.txt"`},
		"gpus":     0,
	})
	if code != http.StatusCreated {
		t.Fatalf("create job: %d %s", code, string(body))
	}
	var job model.Job
	_ = json.Unmarshal(body, &job)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_, b := doJSONReq(t, "GET", env.baseURL+"/api/jobs/"+job.ID, nil)
		_ = json.Unmarshal(b, &job)
		if job.Status == model.JobStatusSucceeded {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if job.Status != model.JobStatusSucceeded {
		t.Fatalf("expected succeeded, got %s", job.Status)
	}

	// Stop the local worker completely!
	sCode, _ := doJSONReq(t, "POST", env.baseURL+"/api/nodes/local/stop", nil)
	if sCode != http.StatusOK {
		t.Fatalf("stop node: %d", sCode)
	}

	// Logs must still be readable (non-follow JSON and follow=1 SSE).
	lCode, lBody := doJSONReq(t, "GET", env.baseURL+"/api/jobs/"+job.ID+"/logs", nil)
	if lCode != http.StatusOK || !strings.Contains(string(lBody), "persisted-log-line") {
		t.Fatalf("expected persisted logs after worker stop, got %d %s", lCode, string(lBody))
	}

	sseCode, sseBody := doJSONReq(t, "GET", env.baseURL+"/api/jobs/"+job.ID+"/logs?follow=1", nil)
	if sseCode != http.StatusOK || !strings.Contains(string(sseBody), "persisted-log-line") || !strings.Contains(string(sseBody), "event: eof") {
		t.Fatalf("expected persisted SSE logs + eof, got %d %s", sseCode, string(sseBody))
	}

	// Files & artifacts must still be listable and downloadable.
	fCode, fBody := doJSONReq(t, "GET", env.baseURL+"/api/jobs/"+job.ID+"/files?path=artifacts", nil)
	if fCode != http.StatusOK || !strings.Contains(string(fBody), "out.txt") {
		t.Fatalf("expected persisted artifact listing, got %d %s", fCode, string(fBody))
	}

	dCode, dBody := doJSONReq(t, "GET", env.baseURL+"/api/jobs/"+job.ID+"/files?path=artifacts/out.txt&download=1", nil)
	if dCode != http.StatusOK || strings.TrimSpace(string(dBody)) != "persisted-art" {
		t.Fatalf("expected persisted artifact download, got %d %q", dCode, string(dBody))
	}
}

func TestSettingsAPI(t *testing.T) {
	env := setupTestController(t)

	// Default settings.
	code, data := doJSONReq(t, "GET", env.baseURL+"/api/settings", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/settings: %d %s", code, string(data))
	}
	var s model.Settings
	if err := json.Unmarshal(data, &s); err != nil ||
		s.UsageSampleIntervalSec != 30 ||
		s.UsageRetentionHours != 72 ||
		s.DefaultMaxRetries != 1 ||
		s.DefaultOnFailure != "continue" ||
		s.DefaultNotifyOn != "smart" ||
		s.DefaultNotifyDebounceSec != 30 ||
		s.CancelGraceSeconds != 5 ||
		s.ExternalGPUBusyPercent != 50 ||
		s.ArtifactMaxMB != 100 {
		t.Fatalf("unexpected default settings: %s (err=%v)", string(data), err)
	}

	// Out-of-range / invalid enum validation.
	for _, badBody := range []map[string]any{
		{"usage_sample_interval_sec": 2},
		{"usage_retention_hours": 1000},
		{"default_max_retries": 20},
		{"default_on_failure": "invalid"},
		{"default_notify_on": "invalid"},
		{"cancel_grace_seconds": 0},
		{"external_gpu_busy_percent": -1},
		{"external_gpu_busy_percent": 101},
		{"unknown_setting": 1},
		{"artifact_max_mb": 5000},
	} {
		badCode, _ := doJSONReq(t, "PUT", env.baseURL+"/api/settings", badBody)
		if badCode != http.StatusBadRequest {
			t.Fatalf("expected 400 for %v, got %d", badBody, badCode)
		}
	}

	// Valid update + persistence.
	code, data = doJSONReq(t, "PUT", env.baseURL+"/api/settings", map[string]any{
		"usage_sample_interval_sec":   25,
		"usage_retention_hours":       168,
		"default_max_retries":         3,
		"default_on_failure":          "stop_batch",
		"default_notify_on":           "batch_only",
		"default_notify_debounce_sec": 60,
		"cancel_grace_seconds":        15,
		"external_gpu_busy_percent":   0,
		"artifact_max_mb":             250,
	})
	if code != http.StatusOK {
		t.Fatalf("PUT /api/settings: %d %s", code, string(data))
	}

	code, data = doJSONReq(t, "GET", env.baseURL+"/api/settings", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/settings after update: %d", code)
	}
	if err := json.Unmarshal(data, &s); err != nil ||
		s.UsageSampleIntervalSec != 25 ||
		s.UsageRetentionHours != 168 ||
		s.DefaultMaxRetries != 3 ||
		s.DefaultOnFailure != "stop_batch" ||
		s.DefaultNotifyOn != "batch_only" ||
		s.DefaultNotifyDebounceSec != 60 ||
		s.CancelGraceSeconds != 15 ||
		s.ExternalGPUBusyPercent != 0 ||
		s.ArtifactMaxMB != 250 {
		t.Fatalf("unexpected updated settings: %s (err=%v)", string(data), err)
	}

	kv, err := env.store.GetSettings(context.Background())
	if err != nil || kv["usage_sample_interval_sec"] != "25" || kv["artifact_max_mb"] != "250" {
		t.Fatalf("settings not persisted in SQLite: %+v err=%v", kv, err)
	}

	// Creating a job without explicit retries/policy inherits updated settings.
	jCode, jBody := doJSONReq(t, "POST", env.baseURL+"/api/jobs", map[string]any{
		"batch_id": "settings-b1",
		"name":     "j1",
		"command":  []string{"true"},
	})
	if jCode != http.StatusCreated {
		t.Fatalf("create job: %d %s", jCode, string(jBody))
	}
	var job model.Job
	_ = json.Unmarshal(jBody, &job)
	if job.MaxRetries != 3 {
		t.Fatalf("expected job to inherit default_max_retries=3, got %d", job.MaxRetries)
	}
	batch, err := env.store.GetBatch(context.Background(), "settings-b1")
	if err != nil || batch.OnFailure != model.OnFailureStopBatch || batch.NotifyOn != model.NotifyBatchOnly || batch.NotifyDebounceSec != 60 {
		t.Fatalf("expected batch to inherit settings defaults, got %+v err=%v", batch, err)
	}
}

func TestBatchMetricsSummaryAndTestEndpoints(t *testing.T) {
	env := setupTestController(t)
	ctx := context.Background()

	// 1. Batch metrics-summary with train + test phases.
	_ = env.store.CreateBatch(ctx, &model.Batch{ID: "sum-b1"})
	_ = env.store.CreateJob(ctx, &model.Job{ID: "sum-j1", BatchID: "sum-b1", Name: "exp1", Command: []string{"true"}, Status: model.JobStatusSucceeded, Attempt: 1, ExecutionID: "sum-run"})
	_ = env.store.InsertJobMetric(ctx, &model.JobMetric{JobID: "sum-j1", ExecutionID: "sum-run", ReportIndex: 1, Phase: "train", Metrics: map[string]float64{"loss": 0.5}})
	_ = env.store.InsertJobMetric(ctx, &model.JobMetric{JobID: "sum-j1", ExecutionID: "sum-run", ReportIndex: 2, Phase: "train", Metrics: map[string]float64{"loss": 0.2}})
	_ = env.store.InsertJobMetric(ctx, &model.JobMetric{JobID: "sum-j1", ExecutionID: "sum-run", ReportIndex: 3, Phase: "test", Metrics: map[string]float64{"acc": 0.94}})

	code, data := doJSONReq(t, "GET", env.baseURL+"/api/batches/sum-b1/metrics-summary", nil)
	if code != http.StatusOK {
		t.Fatalf("metrics-summary: %d %s", code, string(data))
	}
	var sum results.Batch
	if err := json.Unmarshal(data, &sum); err != nil {
		t.Fatalf("unmarshal metrics-summary: %v", err)
	}
	if len(sum.Rows) != 1 || sum.Rows[0].PhaseMetrics["test"]["acc"].Value != 0.94 || sum.Rows[0].PhaseMetrics["train"]["loss"].Value != 0.2 {
		t.Fatalf("unexpected metrics-summary: %+v", sum)
	}

	// 2. POST /api/nodes/test (local)
	tCode, tData := doJSONReq(t, "POST", env.baseURL+"/api/nodes/test", map[string]any{
		"kind":     "local",
		"data_dir": env.workerDir,
	})
	if tCode != http.StatusOK {
		t.Fatalf("nodes/test: %d %s", tCode, string(tData))
	}
	var nodeTestResp struct {
		OK         bool    `json:"ok"`
		Arch       string  `json:"arch"`
		DiskFreeGB float64 `json:"disk_free_gb"`
	}
	_ = json.Unmarshal(tData, &nodeTestResp)
	if !nodeTestResp.OK || nodeTestResp.Arch == "" || nodeTestResp.DiskFreeGB <= 0 {
		t.Fatalf("unexpected nodes/test response: %s", string(tData))
	}

	// 3. POST /api/notifiers/{name}/test
	outFile := filepath.Join(t.TempDir(), "test_notify.txt")
	_, _ = doJSONReq(t, "POST", env.baseURL+"/api/notifiers", map[string]any{
		"name":    "test-cmd",
		"kind":    "command",
		"enabled": true,
		"config": map[string]any{
			"command_template": "echo '{{.EventType}}' > " + outFile,
		},
	})
	nCode, nData := doJSONReq(t, "POST", env.baseURL+"/api/notifiers/test-cmd/test", nil)
	if nCode != http.StatusOK || !strings.Contains(string(nData), `"ok":true`) {
		t.Fatalf("notifiers/test: %d %s", nCode, string(nData))
	}
	b, err := os.ReadFile(outFile)
	if err != nil || strings.TrimSpace(string(b)) != "test" {
		t.Fatalf("expected test notification output, got err=%v content=%q", err, string(b))
	}
}

func TestSetDefaultNodeAndTelemetry(t *testing.T) {
	env := setupTestController(t)
	registerAndStartLocalNode(t, env)

	// Create a second node and set it as default via POST /api/nodes/{id}/default.
	code, _ := doJSONReq(t, "POST", env.baseURL+"/api/nodes", map[string]any{
		"id":        "gpu-02",
		"kind":      "ssh",
		"ssh_host":  "gpu-02.internal",
		"work_root": "/tmp/w",
		"data_dir":  "/tmp/d",
	})
	if code != http.StatusCreated {
		t.Fatalf("create gpu-02: %d", code)
	}

	dCode, dData := doJSONReq(t, "POST", env.baseURL+"/api/nodes/gpu-02/default", nil)
	if dCode != http.StatusOK {
		t.Fatalf("set default: %d %s", dCode, string(dData))
	}

	// Verify local is no longer default and gpu-02 is default, and local has os_info/hostname populated.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		_, lData := doJSONReq(t, "GET", env.baseURL+"/api/nodes", nil)
		var nodes []*model.Node
		_ = json.Unmarshal(lData, &nodes)
		var localNode, gpu02 *model.Node
		for _, n := range nodes {
			if n.ID == "local" {
				localNode = n
			} else if n.ID == "gpu-02" {
				gpu02 = n
			}
		}
		if localNode != nil && gpu02 != nil && !localNode.IsDefault && gpu02.IsDefault && localNode.OSInfo != "" && localNode.Hostname != "" {
			return
		}
		time.Sleep(40 * time.Millisecond)
	}
	t.Fatalf("expected exclusive default on gpu-02 and OSInfo/Hostname populated on local")
}

func TestReconcileOrphanedJobsAfterWorkerRestart(t *testing.T) {
	env := setupTestController(t)
	ctx := context.Background()

	if err := env.store.CreateBatch(ctx, &model.Batch{ID: "b-orphan"}); err != nil {
		t.Fatal(err)
	}
	queuedJob := &model.Job{
		ID:           "j-orph-q",
		BatchID:      "b-orphan",
		Name:         "q1",
		Command:      []string{"echo", "q"},
		Status:       model.JobStatusQueued,
		AssignedNode: "local",
		ExecutionID:  "exec-lost-q",
		Attempt:      1,
		MaxRetries:   0,
	}
	runningJob := &model.Job{
		ID:           "j-orph-r",
		BatchID:      "b-orphan",
		Name:         "r1",
		Command:      []string{"echo", "r"},
		Status:       model.JobStatusRunning,
		AssignedNode: "local",
		ExecutionID:  "exec-lost-r",
		Attempt:      1,
		MaxRetries:   0,
	}
	if err := env.store.CreateJob(ctx, queuedJob); err != nil {
		t.Fatal(err)
	}
	if err := env.store.CreateJob(ctx, runningJob); err != nil {
		t.Fatal(err)
	}

	// Worker reports no active executions (simulating restart).
	env.ctrl.reconcileOrphanedJobs(ctx, "local", map[string]struct{}{})

	gotQ, err := env.store.GetJob(ctx, "j-orph-q")
	if err != nil {
		t.Fatal(err)
	}
	if gotQ.Status != model.JobStatusQueued || gotQ.ExecutionID != "" || gotQ.AssignedNode != "" {
		t.Fatalf("expected lost queued job to be reset for re-dispatch, got %+v", gotQ)
	}

	gotR, err := env.store.GetJob(ctx, "j-orph-r")
	if err != nil {
		t.Fatal(err)
	}
	if gotR.Status != model.JobStatusFailed || !strings.Contains(gotR.FailureReason, "worker lost execution") {
		t.Fatalf("expected lost running job (no retries left) to fail, got %+v", gotR)
	}
	for _, job := range []*model.Job{queuedJob, runningJob} {
		attempts, err := env.store.ListJobAttempts(ctx, job.ID)
		if err != nil || len(attempts) != 1 || attempts[0].ExecutionID != job.ExecutionID || attempts[0].ExitCode != nil ||
			attempts[0].Status != model.JobStatusFailed || !strings.Contains(attempts[0].FailureReason, "worker lost execution") {
			t.Fatalf("missing lost execution: %+v, %v", attempts, err)
		}
	}
}

func TestReorderQueuedJobsByPosition(t *testing.T) {
	env := setupTestController(t)
	ctx := context.Background()

	if err := env.store.CreateBatch(ctx, &model.Batch{ID: "b-ro"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"j1", "j2", "j3"} {
		if err := env.store.CreateJob(ctx, &model.Job{
			ID:      "id-" + name,
			BatchID: "b-ro",
			Name:    name,
			Command: []string{"echo", name},
			Status:  model.JobStatusQueued,
		}); err != nil {
			t.Fatal(err)
		}
	}

	// Move j3 (index 2) to position 1 -> expected order: j1, j3, j2.
	code, body := doJSONReq(t, "POST", env.baseURL+"/api/jobs/id-j3/reorder", map[string]any{
		"action":   "position",
		"position": 1,
	})
	if code != http.StatusOK {
		t.Fatalf("reorder failed: %d %s", code, string(body))
	}
	queued, err := env.store.ListJobs(ctx, store.JobFilter{Status: model.JobStatusQueued})
	if err != nil {
		t.Fatal(err)
	}
	if len(queued) != 3 || queued[0].ID != "id-j1" || queued[1].ID != "id-j3" || queued[2].ID != "id-j2" {
		t.Fatalf("unexpected queue order after --pos 1: %v, %v, %v", queued[0].ID, queued[1].ID, queued[2].ID)
	}
}

func TestReconcileRunningExecSeparatesProgressAndMetrics(t *testing.T) {
	env := setupTestController(t)
	ctx := context.Background()

	if err := env.store.CreateBatch(ctx, &model.Batch{ID: "b-prog"}); err != nil {
		t.Fatal(err)
	}
	job := &model.Job{
		ID:          "id-prog",
		BatchID:     "b-prog",
		Name:        "train",
		Command:     []string{"echo", "ok"},
		Status:      model.JobStatusRunning,
		ExecutionID: "exec-prog-1",
	}
	if err := env.store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	// Report 1: status message only (no metrics)
	// Report 2: progress only (no metrics)
	// Report 3: metrics only (step + metrics)
	step7 := 7.0
	pct45 := 45.0
	entries := []model.WorkerMetricEntry{
		{Timestamp: 100, Phase: "train", Message: "evaluating"},
		{Timestamp: 101, Phase: "train", Step: &step7, Percent: &pct45},
		{Timestamp: 102, Phase: "train", Step: &step7, Metrics: map[string]float64{"loss": 0.62}},
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(entries)
	}))
	defer ts.Close()
	wc := transport.NewHTTPWorkerClient(ts.URL, "tok", nil)

	env.ctrl.reconcileRunningExec(ctx, wc, model.WorkerExecSummary{
		ExecutionID: "exec-prog-1",
		JobID:       "id-prog",
	}, 0)

	storedMetrics, err := env.store.ListJobMetrics(ctx, "id-prog", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(storedMetrics) != 1 || storedMetrics[0].Metrics["loss"] != 0.62 {
		t.Fatalf("expected only 1 metric row (ignoring progress/message-only entries), got %+v", storedMetrics)
	}

	gotJob, err := env.store.GetJob(ctx, "id-prog")
	if err != nil {
		t.Fatal(err)
	}
	if gotJob.Progress == nil || gotJob.Progress.Message != "evaluating" ||
		gotJob.Progress.Percent == nil || *gotJob.Progress.Percent != 45.0 ||
		gotJob.Progress.Step == nil || *gotJob.Progress.Step != 7.0 {
		t.Fatalf("expected merged progress preserving message/percent/step, got %+v", gotJob.Progress)
	}
}

func TestArchiveActiveBatchConflictAndUnarchive(t *testing.T) {
	env := setupTestController(t)
	ctx := context.Background()

	if err := env.store.CreateBatch(ctx, &model.Batch{ID: "b-arch"}); err != nil {
		t.Fatal(err)
	}
	job := &model.Job{
		ID:      "id-arch-1",
		BatchID: "b-arch",
		Name:    "step1",
		Command: []string{"echo", "hi"},
		Status:  model.JobStatusRunning,
	}
	if err := env.store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}

	code, _ := doJSONReq(t, "POST", env.baseURL+"/api/batches/b-arch/archive", nil)
	if code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict when archiving active batch, got %d", code)
	}

	job.Status = model.JobStatusSucceeded
	if err := env.store.UpdateJob(ctx, job); err != nil {
		t.Fatal(err)
	}

	code, _ = doJSONReq(t, "POST", env.baseURL+"/api/batches/b-arch/archive", nil)
	if code != http.StatusOK {
		t.Fatalf("expected 200 when archiving completed batch, got %d", code)
	}
	b, err := env.store.GetBatch(ctx, "b-arch")
	if err != nil || !b.Archived {
		t.Fatalf("expected batch to be archived, got %+v err=%v", b, err)
	}

	code, _ = doJSONReq(t, "POST", env.baseURL+"/api/batches/b-arch/unarchive", nil)
	if code != http.StatusOK {
		t.Fatalf("expected 200 when unarchiving batch, got %d", code)
	}
	b, err = env.store.GetBatch(ctx, "b-arch")
	if err != nil || b.Archived {
		t.Fatalf("expected batch to be unarchived, got %+v err=%v", b, err)
	}
}

func TestArchiveCompletedBatches(t *testing.T) {
	env := setupTestController(t)
	ctx := t.Context()
	groups := map[string][]model.JobStatus{
		"done":       {model.JobStatusSucceeded},
		"mixed":      {model.JobStatusFailed, model.JobStatusBlocked, model.JobStatusCancelled},
		"empty":      {},
		"already":    {model.JobStatusSucceeded},
		"active":     {model.JobStatusSucceeded, model.JobStatusRunning},
		"waiting":    {model.JobStatusQueued},
		"syncing":    {model.JobStatusSyncing},
		"collecting": {model.JobStatusCollecting},
	}
	for id, statuses := range groups {
		if err := env.store.CreateBatch(ctx, &model.Batch{ID: id, Archived: id == "already"}); err != nil {
			t.Fatal(err)
		}
		for _, status := range statuses {
			name := id + "-" + string(status)
			if err := env.store.CreateJob(ctx, &model.Job{ID: name, BatchID: id, Name: name, Command: []string{"true"}, Status: status}); err != nil {
				t.Fatal(err)
			}
		}
	}
	endpoint := env.baseURL + "/api/batches/archive-completed"
	for _, invalid := range []map[string]any{{}, {"all": false}, {"all": true, "batch_ids": []string{"active"}}} {
		if code, _ := doJSONReq(t, "POST", endpoint, invalid); code != http.StatusBadRequest {
			t.Fatalf("accepted ambiguous request: %v", invalid)
		}
	}
	check := func(req map[string]any, want string) {
		t.Helper()
		code, data := doJSONReq(t, "POST", endpoint, req)
		var got struct {
			Count    int      `json:"count"`
			Archived []string `json:"archived"`
		}
		if code != 200 || json.Unmarshal(data, &got) != nil || got.Archived == nil || got.Count != len(got.Archived) || strings.Join(got.Archived, ",") != want {
			t.Fatalf("archive %v: %d %s", req, code, data)
		}
	}
	check(map[string]any{"batch_ids": []string{}}, "")
	check(map[string]any{"batch_ids": []string{"done", "active", "already", "unknown", "done"}}, "done")
	check(map[string]any{"all": true}, "mixed")
	check(map[string]any{"all": true}, "")
	for id := range groups {
		b, err := env.store.GetBatch(ctx, id)
		if err != nil || b.Archived != (id == "done" || id == "mixed" || id == "already") {
			t.Fatalf("unexpected %s: %+v %v", id, b, err)
		}
	}
}
