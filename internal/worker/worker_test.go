package worker

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func startTestServer(t *testing.T, token string, grace time.Duration) (*Server, string) {
	t.Helper()
	dataDir := t.TempDir()
	srv, err := NewServer(Config{
		ListenAddr:        "127.0.0.1:0",
		Token:             token,
		DataDir:           dataDir,
		NvidiaSMI:         "/nonexistent/nvidia-smi",
		Version:           "test-v1",
		CancelGracePeriod: grace,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Start(ctx)
	}()

	// Wait for the listener to bind a non-zero port.
	deadline := time.Now().Add(3 * time.Second)
	var addr string
	for time.Now().Before(deadline) {
		a := srv.ListenAddr()
		if a != "" && !strings.HasSuffix(a, ":0") {
			addr = a
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if addr == "" {
		cancel()
		t.Fatalf("server failed to bind within timeout")
	}

	t.Cleanup(func() {
		cancel()
		<-errCh
	})

	return srv, "http://" + addr
}

func doAuthReq(t *testing.T, method, url, token string, body any) *http.Response {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, r)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("Do(%s %s): %v", method, url, err)
	}
	return resp
}

func TestAuthAndHealth(t *testing.T) {
	_, baseURL := startTestServer(t, "tok-123", 0)

	// No token -> 401
	resp := doAuthReq(t, "GET", baseURL+"/health", "", nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", resp.StatusCode)
	}

	// Wrong token -> 401
	resp = doAuthReq(t, "GET", baseURL+"/health", "wrong", nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 with wrong token, got %d", resp.StatusCode)
	}

	// Valid token -> 200
	resp = doAuthReq(t, "GET", baseURL+"/health", "tok-123", nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	var h model.WorkerHealthResponse
	if err := json.NewDecoder(resp.Body).Decode(&h); err != nil {
		t.Fatalf("decode health: %v", err)
	}
	if h.Version != "test-v1" || h.PID == 0 {
		t.Fatalf("unexpected health: %+v", h)
	}

	// /report/{exec_id} should NOT require Bearer token (returns 404 for unknown exec_id, not 401).
	resp = doAuthReq(t, "POST", baseURL+"/report/unknown", "", map[string]any{"step": 1})
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for unauthenticated /report/unknown, got %d", resp.StatusCode)
	}
}

func TestExecReportLogsFilesAndAck(t *testing.T) {
	srv, baseURL := startTestServer(t, "tok-abc", 0)
	outDir := filepath.Join(t.TempDir(), "job-out")

	// Exercise the raw reporting endpoint from the job when either client is available.
	reportCmd := `echo "line1:$TARMAC_JOB_ID:$CUDA_VISIBLE_DEVICES:$PYTHONUNBUFFERED"
echo "line2" >&2
mkdir -p "$TARMAC_ARTIFACTS_DIR"
echo "artifact-data" > "$TARMAC_ARTIFACTS_DIR/result.txt"
`
	_, pythonErr := exec.LookPath("python3")
	_, curlErr := exec.LookPath("curl")
	if pythonErr == nil {
		reportCmd += `python3 -c 'import os, urllib.request; req = urllib.request.Request(os.environ["TARMAC_REPORT_URL"], data=b"{\"step\": 5, \"stage\":\"train\",\"current\":5,\"total\":10, \"metrics\": {\"loss\": 0.12}}", headers={"Content-Type": "application/json"}); urllib.request.urlopen(req).read()'` + "\n"
	} else if curlErr == nil {
		reportCmd += `curl -sS -X POST -H "Content-Type: application/json" -d '{"step":5,"stage":"train","current":5,"total":10,"metrics":{"loss":0.12}}' "$TARMAC_REPORT_URL" >/dev/null` + "\n"
	}

	execReq := model.WorkerExecRequest{
		StorageID:   srv.storageID(""),
		ExecutionID: "exec-1",
		JobID:       "job-1",
		BatchID:     "batch-1",
		JobName:     "test-job",
		Command:     []string{reportCmd},
		GPUs:        []string{"GPU-1111"},
		OutputDir:   outDir,
	}
	resp := doAuthReq(t, "POST", baseURL+"/exec", "tok-abc", execReq)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 from /exec, got %d", resp.StatusCode)
	}

	// Poll /status until exec-1 is in completed.
	deadline := time.Now().Add(5 * time.Second)
	var completed bool
	for time.Now().Before(deadline) {
		sResp := doAuthReq(t, "GET", baseURL+"/status", "tok-abc", nil)
		var st model.WorkerStatusResponse
		_ = json.NewDecoder(sResp.Body).Decode(&st)
		sResp.Body.Close()
		if len(st.Completed) == 1 && st.Completed[0].ExecutionID == "exec-1" {
			completed = true
			if st.Completed[0].ExitCode == nil || *st.Completed[0].ExitCode != 0 {
				t.Fatalf("expected exit code 0, got %+v", st.Completed[0])
			}
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !completed {
		t.Fatalf("execution did not complete in time")
	}

	// Verify exit.json persisted.
	exitBytes, err := os.ReadFile(filepath.Join(outDir, "exit.json"))
	if err != nil {
		t.Fatalf("read exit.json: %v", err)
	}
	var exitInfo model.WorkerExitInfo
	if err := json.Unmarshal(exitBytes, &exitInfo); err != nil {
		t.Fatalf("unmarshal exit.json: %v", err)
	}
	if exitInfo.ExitCode != 0 || exitInfo.OOMSuspected || exitInfo.Cancelled {
		t.Fatalf("unexpected exit.json: %+v", exitInfo)
	}

	// Incremental log streaming with offset & limit.
	var fullLog strings.Builder
	var offset int64
	for {
		lResp := doAuthReq(t, "GET", fmt.Sprintf("%s/logs/exec-1?offset=%d&limit=10", baseURL, offset), "tok-abc", nil)
		var lr model.WorkerLogsResponse
		if err := json.NewDecoder(lResp.Body).Decode(&lr); err != nil {
			lResp.Body.Close()
			t.Fatalf("decode logs: %v", err)
		}
		lResp.Body.Close()
		fullLog.WriteString(lr.Data)
		offset = lr.NextOffset
		if lr.EOF {
			break
		}
	}
	logStr := fullLog.String()
	if !strings.Contains(logStr, "line1:job-1:GPU-1111:1") || !strings.Contains(logStr, "line2") {
		t.Fatalf("unexpected logs: %q", logStr)
	}

	// Verify metrics reported via TARMAC_REPORT_URL.
	if pythonErr == nil || curlErr == nil {
		mResp := doAuthReq(t, "GET", baseURL+"/metrics/exec-1", "tok-abc", nil)
		var metrics []model.WorkerMetricEntry
		err := json.NewDecoder(mResp.Body).Decode(&metrics)
		mResp.Body.Close()
		if err != nil || len(metrics) != 1 || metrics[0].Metrics["loss"] != 0.12 ||
			metrics[0].Step == nil || *metrics[0].Step != 5 || metrics[0].StageProgress == nil || *metrics[0].Current != 5 || *metrics[0].Total != 10 {
			t.Fatalf("unexpected report: %+v (%v)", metrics, err)
		}
	}

	// File listing.
	fResp := doAuthReq(t, "GET", baseURL+"/files/exec-1?list=1", "tok-abc", nil)
	var fl model.WorkerFilesListResponse
	if err := json.NewDecoder(fResp.Body).Decode(&fl); err != nil {
		fResp.Body.Close()
		t.Fatalf("decode files list: %v", err)
	}
	fResp.Body.Close()
	if len(fl.Entries) == 0 {
		t.Fatalf("expected non-empty files list")
	}

	// File download.
	dResp := doAuthReq(t, "GET", baseURL+"/files/exec-1?path=artifacts/result.txt&download=1", "tok-abc", nil)
	dBytes, _ := io.ReadAll(dResp.Body)
	dResp.Body.Close()
	if dResp.StatusCode != http.StatusOK || strings.TrimSpace(string(dBytes)) != "artifact-data" {
		t.Fatalf("unexpected download: status=%d body=%q", dResp.StatusCode, string(dBytes))
	}

	// Path traversal blocked.
	tResp := doAuthReq(t, "GET", baseURL+"/files/exec-1?path=../../etc/passwd", "tok-abc", nil)
	tResp.Body.Close()
	if tResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for path traversal, got %d", tResp.StatusCode)
	}

	// Ack removes completed execution from /status.
	aResp := doAuthReq(t, "POST", baseURL+"/ack/exec-1", "tok-abc", nil)
	aResp.Body.Close()
	if aResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from /ack, got %d", aResp.StatusCode)
	}

	sResp := doAuthReq(t, "GET", baseURL+"/status", "tok-abc", nil)
	var st model.WorkerStatusResponse
	_ = json.NewDecoder(sResp.Body).Decode(&st)
	sResp.Body.Close()
	if len(st.Completed) != 0 {
		t.Fatalf("expected 0 completed after ack, got %d", len(st.Completed))
	}
}

func TestFlockPreventsConcurrentExecInSameOutputDir(t *testing.T) {
	srv, baseURL := startTestServer(t, "tok-flock", 0)
	outDir := filepath.Join(t.TempDir(), "shared-out")

	resp := doAuthReq(t, "POST", baseURL+"/exec", "tok-flock", model.WorkerExecRequest{
		StorageID:   srv.storageID(""),
		ExecutionID: "exec-lock-1",
		JobID:       "job-lock-1",
		Command:     []string{"sleep 2"},
		OutputDir:   outDir,
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d", resp.StatusCode)
	}

	// Second execution targeting the same OutputDir must fail with 409 Conflict due to flock.
	resp2 := doAuthReq(t, "POST", baseURL+"/exec", "tok-flock", model.WorkerExecRequest{
		StorageID:   srv.storageID(""),
		ExecutionID: "exec-lock-2",
		JobID:       "job-lock-2",
		Command:     []string{"echo hi"},
		OutputDir:   outDir,
	})
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 Conflict due to flock, got %d", resp2.StatusCode)
	}

	// Cancel first job and wait for exit.json to be written before t.TempDir cleanup.
	cResp := doAuthReq(t, "POST", baseURL+"/cancel/exec-lock-1", "tok-flock", nil)
	cResp.Body.Close()
	waitExecCompleted(t, baseURL, "tok-flock", "exec-lock-1")
}

func decodeTestResponse(t *testing.T, resp *http.Response, status int, out any) {
	t.Helper()
	defer resp.Body.Close()
	if resp.StatusCode != status {
		t.Fatalf("%s: expected HTTP %d, got %s", resp.Request.URL.Path, status, resp.Status)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		t.Fatalf("%s: %v", resp.Request.URL.Path, err)
	}
}

func waitExecCompleted(t *testing.T, baseURL, token, execID string) model.WorkerExecSummary {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		sResp := doAuthReq(t, "GET", baseURL+"/status", token, nil)
		var st model.WorkerStatusResponse
		decodeTestResponse(t, sResp, http.StatusOK, &st)
		for _, c := range st.Completed {
			if c.ExecutionID == execID {
				return c
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("execution %s did not complete before cleanup", execID)
	return model.WorkerExecSummary{}
}

func TestCancelKillsProcessGroup(t *testing.T) {
	srv, baseURL := startTestServer(t, "tok-cancel", 250*time.Millisecond)
	outDir := filepath.Join(t.TempDir(), "cancel-out")

	// Spawn a child process that traps SIGTERM (to also exercise SIGKILL escalation) and writes its PID.
	script := `trap '' TERM
sleep 30 &
CHILD=$!
echo $CHILD > "$TARMAC_OUTPUT_DIR/child.pid"
wait $CHILD
`
	resp := doAuthReq(t, "POST", baseURL+"/exec", "tok-cancel", model.WorkerExecRequest{
		StorageID:   srv.storageID(""),
		ExecutionID: "exec-cancel-1",
		JobID:       "job-cancel-1",
		Command:     []string{script},
		OutputDir:   outDir,
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d", resp.StatusCode)
	}

	// Wait for child.pid to appear.
	pidPath := filepath.Join(outDir, "child.pid")
	var childPID int
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		b, err := os.ReadFile(pidPath)
		if err == nil {
			if p, pErr := strconv.Atoi(strings.TrimSpace(string(b))); pErr == nil && p > 0 {
				childPID = p
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if childPID == 0 {
		t.Fatalf("child.pid not written in time")
	}

	invalid := doAuthReq(t, "POST", baseURL+"/cancel/exec-cancel-1?grace_seconds=0", "tok-cancel", nil)
	invalid.Body.Close()
	if invalid.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid grace accepted: %d", invalid.StatusCode)
	}

	requestedAt := time.Now()
	cResp := doAuthReq(t, "POST", baseURL+"/cancel/exec-cancel-1?grace_seconds=1", "tok-cancel", nil)
	cResp.Body.Close()
	if cResp.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202 from /cancel, got %d", cResp.StatusCode)
	}

	// Wait for execution to finish.
	deadline = time.Now().Add(5 * time.Second)
	var finished bool
	for time.Now().Before(deadline) {
		sResp := doAuthReq(t, "GET", baseURL+"/status", "tok-cancel", nil)
		var st model.WorkerStatusResponse
		_ = json.NewDecoder(sResp.Body).Decode(&st)
		sResp.Body.Close()
		if len(st.Completed) == 1 {
			finished = true
			if time.Since(requestedAt) < time.Second {
				t.Fatal("worker ignored requested grace period")
			}
			if !st.Completed[0].Cancelled || st.Completed[0].OOMSuspect {
				t.Fatalf("expected Cancelled=true and OOMSuspect=false, got %+v", st.Completed[0])
			}
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !finished {
		t.Fatalf("cancelled execution did not finish in time")
	}

	// Verify child process was also killed via killpg.
	time.Sleep(50 * time.Millisecond)
	if err := syscall.Kill(childPID, 0); !errors.Is(err, syscall.ESRCH) {
		t.Fatalf("expected child process %d to be dead (ESRCH), got %v", childPID, err)
	}
}

func TestOOMSuspectedOnUncancelledSIGKILL(t *testing.T) {
	srv, baseURL := startTestServer(t, "tok-oom", 0)
	outDir := filepath.Join(t.TempDir(), "oom-out")

	resp := doAuthReq(t, "POST", baseURL+"/exec", "tok-oom", model.WorkerExecRequest{
		StorageID:   srv.storageID(""),
		ExecutionID: "exec-oom-1",
		JobID:       "job-oom-1",
		Command:     []string{"kill -9 $$"},
		OutputDir:   outDir,
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d", resp.StatusCode)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		sResp := doAuthReq(t, "GET", baseURL+"/status", "tok-oom", nil)
		var st model.WorkerStatusResponse
		_ = json.NewDecoder(sResp.Body).Decode(&st)
		sResp.Body.Close()
		if len(st.Completed) == 1 {
			c := st.Completed[0]
			if !c.OOMSuspect || c.Cancelled || c.ExitCode == nil || *c.ExitCode != 137 {
				t.Fatalf("expected OOMSuspect=true and exit_code=137, got %+v", c)
			}
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("oom execution did not complete in time")
}

func TestSysStatsParsing(t *testing.T) {
	stat1 := `cpu  100 0 50 850 0 0 0 0 0 0
cpu0 100 0 50 850 0 0 0 0 0 0
`
	tot1, idle1, ok := parseProcStat(stat1)
	if !ok || tot1 != 1000 || idle1 != 850 {
		t.Fatalf("unexpected parseProcStat 1: ok=%v tot=%d idle=%d", ok, tot1, idle1)
	}

	mem := `MemTotal:       16384000 kB
MemFree:         2048000 kB
MemAvailable:    8192000 kB
`
	usedMB, totalMB := parseMemInfoMB(mem)
	if totalMB != 16000 || usedMB != 8000 {
		t.Fatalf("unexpected parseMemInfoMB: used=%d total=%d", usedMB, totalMB)
	}

	osInfo := formatOSInfo(`PRETTY_NAME="Ubuntu 24.04.1 LTS"`, "Linux version 5.15.153.1-microsoft-standard-WSL2", "linux", "amd64")
	if osInfo != "Ubuntu 24.04.1 LTS (WSL2) · amd64" {
		t.Fatalf("unexpected formatOSInfo: %q", osInfo)
	}
}

func TestPasswordEnrollRotateAndOwnerIsolation(t *testing.T) {
	dataDir := t.TempDir()
	srv, err := NewServer(Config{
		ListenAddr:        "127.0.0.1:0",
		Token:             "admin-tok",
		Password:          "secret-pass",
		DataDir:           dataDir,
		NvidiaSMI:         "/nonexistent",
		MaxCPUJobs:        2,
		CancelGracePeriod: 200 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Start(ctx) }()
	t.Cleanup(func() { cancel(); <-done })

	var baseURL string
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if addr := srv.ListenAddr(); addr != "" && !strings.HasSuffix(addr, ":0") {
			baseURL = "http://" + addr
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Wrong password -> 401
	resp := doAuthReq(t, "POST", baseURL+"/enroll", "", model.WorkerEnrollRequest{
		Password: "wrong",
		ClientID: "alice",
	})
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong password, got %d", resp.StatusCode)
	}

	// Enroll alice & bob
	enroll := func(clientID string, rotate bool) model.WorkerEnrollResponse {
		r := doAuthReq(t, "POST", baseURL+"/enroll", "", model.WorkerEnrollRequest{
			Password: "secret-pass",
			ClientID: clientID,
			Rotate:   rotate,
		})
		defer r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Fatalf("enroll %s failed: %d", clientID, r.StatusCode)
		}
		var out model.WorkerEnrollResponse
		if err := json.NewDecoder(r.Body).Decode(&out); err != nil {
			t.Fatalf("decode enroll: %v", err)
		}
		return out
	}

	alice1 := enroll("alice", false)
	aliceAgain := enroll("alice", false)
	if alice1.Token == "" || alice1.Token != aliceAgain.Token {
		t.Fatalf("expected stable token for repeat enroll: %+v vs %+v", alice1, aliceAgain)
	}
	aliceRotated := enroll("alice", true)
	if aliceRotated.Token == alice1.Token {
		t.Fatalf("expected rotated token to change")
	}
	// Old token must be rejected
	oldResp := doAuthReq(t, "GET", baseURL+"/health", alice1.Token, nil)
	oldResp.Body.Close()
	if oldResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected old rotated token to fail with 401, got %d", oldResp.StatusCode)
	}

	bob := enroll("bob", false)

	// Alice submits an exec
	r := doAuthReq(t, "POST", baseURL+"/exec", aliceRotated.Token, model.WorkerExecRequest{
		StorageID:   srv.storageID("alice"),
		ExecutionID: "alice-exec-1",
		JobID:       "j-alice-1",
		Command:     []string{"sleep 2"},
		OutputDir:   "jobs/alice-out",
	})
	r.Body.Close()
	if r.StatusCode != http.StatusCreated {
		t.Fatalf("alice exec failed: %d", r.StatusCode)
	}

	// Bob cannot cancel or read Alice's logs -> 403
	cResp := doAuthReq(t, "POST", baseURL+"/cancel/alice-exec-1", bob.Token, nil)
	cResp.Body.Close()
	if cResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for bob cancelling alice exec, got %d", cResp.StatusCode)
	}
	lResp := doAuthReq(t, "GET", baseURL+"/logs/alice-exec-1", bob.Token, nil)
	lResp.Body.Close()
	if lResp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for bob reading alice logs, got %d", lResp.StatusCode)
	}

	// Admin can cancel Alice's exec
	aResp := doAuthReq(t, "POST", baseURL+"/cancel/alice-exec-1", "admin-tok", nil)
	aResp.Body.Close()
	if aResp.StatusCode != http.StatusAccepted && aResp.StatusCode != http.StatusOK {
		t.Fatalf("expected admin cancel ok, got %d", aResp.StatusCode)
	}
	waitExecCompleted(t, baseURL, "admin-tok", "alice-exec-1")
}

func TestWorkerQueueReorderAndCancelQueued(t *testing.T) {
	srv, baseURL := startTestServer(t, "tok-q", 150*time.Millisecond)
	tmp := t.TempDir()

	// Submit 3 CPU jobs (MaxCPUJobs defaults to 1):
	// q1 runs immediately, q2 and q3 queue at positions 0 and 1.
	r1 := doAuthReq(t, "POST", baseURL+"/exec", "tok-q", model.WorkerExecRequest{
		StorageID:   srv.storageID(""),
		ExecutionID: "q1",
		JobID:       "j1",
		Command:     []string{"exec sleep 60"},
		OutputDir:   filepath.Join(tmp, "q1"),
	})
	var resp1 model.WorkerExecResponse
	decodeTestResponse(t, r1, http.StatusCreated, &resp1)
	if resp1.Status != "running" {
		t.Fatalf("expected q1 running, got %+v", resp1)
	}

	// A retry shares its output directory with a previous execution.
	q2Dir := filepath.Join(tmp, "q2")
	if err := os.Mkdir(q2Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(q2Dir, "metrics.jsonl"), []byte(`{"message":"previous attempt"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(q2Dir, "output.log"), []byte("ERROR previous attempt\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	checkEmptyLog := func(done bool) {
		t.Helper()
		logs := doAuthReq(t, "GET", baseURL+"/logs/q2?level=ERROR&tail=5", "tok-q", nil)
		defer logs.Body.Close()
		var page model.WorkerLogsResponse
		err := json.NewDecoder(logs.Body).Decode(&page)
		if err != nil || page.Data != "" || page.EOF != done || page.NextOffset != 0 {
			t.Fatalf("queued retry read stale logs: %+v, %v", page, err)
		}
	}
	r2 := doAuthReq(t, "POST", baseURL+"/exec", "tok-q", model.WorkerExecRequest{
		StorageID:   srv.storageID(""),
		ExecutionID: "q2",
		JobID:       "j2",
		Command:     []string{"echo q2-ran"},
		OutputDir:   q2Dir,
	})
	var resp2 model.WorkerExecResponse
	decodeTestResponse(t, r2, http.StatusCreated, &resp2)
	if resp2.Status != "queued" || resp2.QueuePosition != 0 {
		t.Fatalf("expected q2 queued at 0, got %+v", resp2)
	}

	r3 := doAuthReq(t, "POST", baseURL+"/exec", "tok-q", model.WorkerExecRequest{
		StorageID:   srv.storageID(""),
		ExecutionID: "q3",
		JobID:       "j3",
		Command:     []string{"echo q3-ran"},
		OutputDir:   filepath.Join(tmp, "q3"),
	})
	var resp3 model.WorkerExecResponse
	decodeTestResponse(t, r3, http.StatusCreated, &resp3)
	if resp3.Status != "queued" || resp3.QueuePosition != 1 {
		t.Fatalf("expected q3 queued at 1, got %+v", resp3)
	}

	checkEmptyLog(false)
	// Move q3 to front (position 0)
	roResp := doAuthReq(t, "POST", baseURL+"/queue/q3/reorder", "tok-q", model.WorkerReorderRequest{Action: "front"})
	var ro model.WorkerReorderResponse
	decodeTestResponse(t, roResp, http.StatusOK, &ro)
	if ro.QueuePosition != 0 {
		t.Fatalf("expected q3 at pos 0, got status=%d resp=%+v", roResp.StatusCode, ro)
	}

	// Cancel q2 while queued -> immediately cancelled
	c2 := doAuthReq(t, "POST", baseURL+"/cancel/q2", "tok-q", nil)
	c2.Body.Close()
	if c2.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 cancelling queued q2, got %d", c2.StatusCode)
	}
	metrics := doAuthReq(t, "GET", baseURL+"/metrics/q2", "tok-q", nil)
	var entries []json.RawMessage
	err := json.NewDecoder(metrics.Body).Decode(&entries)
	metrics.Body.Close()
	if metrics.StatusCode != http.StatusOK || err != nil || entries == nil || len(entries) != 0 {
		t.Fatalf("cancelled retry should have no reports: %s, %v, %v", metrics.Status, entries, err)
	}

	checkEmptyLog(true)
	ack := doAuthReq(t, "POST", baseURL+"/ack/q2", "tok-q", nil)
	ack.Body.Close()
	if ack.StatusCode != http.StatusOK {
		t.Fatal(ack.Status)
	}
	checkEmptyLog(true)

	// Cancel running q1 -> q3 should automatically dequeue and run to completion
	c1 := doAuthReq(t, "POST", baseURL+"/cancel/q1", "tok-q", nil)
	c1.Body.Close()
	if c1.StatusCode != http.StatusAccepted {
		t.Fatal(c1.Status)
	}

	done := waitExecCompleted(t, baseURL, "tok-q", "q3")
	if done.ExitCode == nil || *done.ExitCode != 0 {
		t.Fatalf("expected q3 to succeed after q1 cancelled: %+v", done)
	}
}

func TestResolveWorkerPathOwnerConfinement(t *testing.T) {
	dataDir := t.TempDir()
	srv, err := NewServer(Config{
		ListenAddr: "127.0.0.1:0",
		Token:      "tok",
		DataDir:    dataDir,
		NvidiaSMI:  "/nonexistent",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	// Enrolled owner: valid relative path stays strictly inside <dataDir>/owners/alice.
	got, err := srv.resolveWorkerPath("alice", "workspaces/proj")
	if err != nil {
		t.Fatalf("expected valid relative path, got err: %v", err)
	}
	want := filepath.Join(dataDir, "owners", "alice", "workspaces", "proj")
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	// Enrolled owner: explicit absolute path (e.g. mounted dataset/disk) is allowed.
	if absGot, err := srv.resolveWorkerPath("alice", "/mnt/data/proj"); err != nil || absGot != "/mnt/data/proj" {
		t.Fatalf("expected explicit absolute path to be allowed, got %q err=%v", absGot, err)
	}

	// Enrolled owner: relative .. traversal must be rejected.
	for _, bad := range []string{"../bob/jobs", "workspaces/../../bob"} {
		if p, err := srv.resolveWorkerPath("alice", bad); err == nil {
			t.Fatalf("expected owner escape path %q to fail, got %q", bad, p)
		}
	}
}

func TestSyncPreservesUntrackedFilesAndDeletesRemovedTrackedFiles(t *testing.T) {
	_, baseURL := startTestServer(t, "tok-sync", 100*time.Millisecond)
	destDir := t.TempDir()

	// Pre-existing untracked environment files on the worker (e.g. .venv, cache).
	venvBin := filepath.Join(destDir, ".venv", "bin", "python")
	if err := os.MkdirAll(filepath.Dir(venvBin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(venvBin, []byte("venv-python"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Sync 1: plan with two source files (a.py, b.py) and DeleteExtra=true.
	plan1Resp := doAuthReq(t, "POST", baseURL+"/sync/plan", "tok-sync", model.SyncPlanRequest{
		DestDir: destDir,
		Files: []model.SyncFileMeta{
			{Path: "a.py", Size: 1, SHA256: "00"},
			{Path: "b.py", Size: 1, SHA256: "00"},
		},
		DeleteExtra: true,
	})
	var p1 model.SyncPlanResponse
	if err := json.NewDecoder(plan1Resp.Body).Decode(&p1); err != nil {
		t.Fatal(err)
	}
	plan1Resp.Body.Close()
	if len(p1.ToDelete) != 0 {
		t.Fatalf("expected untracked .venv to not be marked for deletion on first sync, got %v", p1.ToDelete)
	}

	// Apply Sync 1 via tar.gz upload.
	applyTar := func(files map[string]string, toDelete []string) {
		t.Helper()
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		tw := tar.NewWriter(gz)
		for name, content := range files {
			if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(content)), Typeflag: tar.TypeReg}); err != nil {
				t.Fatal(err)
			}
			if _, err := tw.Write([]byte(content)); err != nil {
				t.Fatal(err)
			}
		}
		if len(toDelete) > 0 {
			delBytes, _ := json.Marshal(toDelete)
			if err := tw.WriteHeader(&tar.Header{Name: "__tarmac_delete__.json", Mode: 0o644, Size: int64(len(delBytes)), Typeflag: tar.TypeReg}); err != nil {
				t.Fatal(err)
			}
			if _, err := tw.Write(delBytes); err != nil {
				t.Fatal(err)
			}
		}
		_ = tw.Close()
		_ = gz.Close()
		req, _ := http.NewRequest(http.MethodPost, baseURL+"/sync/apply?dest_dir="+url.QueryEscape(destDir), &buf)
		req.Header.Set("Authorization", "Bearer tok-sync")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("sync apply failed: %d", resp.StatusCode)
		}
	}

	applyTar(map[string]string{"a.py": "print(1)", "b.py": "print(2)"}, nil)

	// Sync 2: b.py removed from source; .venv must survive while b.py is scheduled for deletion.
	plan2Resp := doAuthReq(t, "POST", baseURL+"/sync/plan", "tok-sync", model.SyncPlanRequest{
		DestDir:     destDir,
		Files:       []model.SyncFileMeta{{Path: "a.py", Size: 8, SHA256: "anything"}},
		DeleteExtra: true,
	})
	var p2 model.SyncPlanResponse
	if err := json.NewDecoder(plan2Resp.Body).Decode(&p2); err != nil {
		t.Fatal(err)
	}
	plan2Resp.Body.Close()
	if len(p2.ToDelete) != 1 || p2.ToDelete[0] != "b.py" {
		t.Fatalf("expected only tracked b.py in ToDelete, got %v", p2.ToDelete)
	}

	applyTar(nil, p2.ToDelete)
	if _, err := os.Stat(venvBin); err != nil {
		t.Fatalf("expected .venv to be preserved across syncs: %v", err)
	}
	if _, err := os.Stat(filepath.Join(destDir, "b.py")); !os.IsNotExist(err) {
		t.Fatalf("expected removed tracked file b.py to be deleted, err=%v", err)
	}
}

func TestSyncResetWipesWorkspaceExceptLock(t *testing.T) {
	_, baseURL := startTestServer(t, "tok-reset", 100*time.Millisecond)
	destDir := t.TempDir()

	venvFile := filepath.Join(destDir, ".venv", "pyvenv.cfg")
	lockFile := filepath.Join(destDir, ".tarmac.lock")
	if err := os.MkdirAll(filepath.Dir(venvFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(venvFile, []byte("home = /usr"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lockFile, []byte("lock"), 0o644); err != nil {
		t.Fatal(err)
	}

	resp := doAuthReq(t, "POST", baseURL+"/sync/plan", "tok-reset", model.SyncPlanRequest{
		DestDir:     destDir,
		Files:       []model.SyncFileMeta{{Path: "main.py", Size: 5, SHA256: "ab"}},
		DeleteExtra: true,
		Reset:       true,
	})
	var plan model.SyncPlanResponse
	if err := json.NewDecoder(resp.Body).Decode(&plan); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	if len(plan.NeedUpload) != 1 || plan.NeedUpload[0] != "main.py" {
		t.Fatalf("expected main.py in NeedUpload after reset, got %v", plan.NeedUpload)
	}
	if _, err := os.Stat(venvFile); !os.IsNotExist(err) {
		t.Fatalf("expected .venv to be removed on reset, err=%v", err)
	}
	if _, err := os.Stat(lockFile); err != nil {
		t.Fatalf("expected .tarmac.lock to be preserved on reset: %v", err)
	}
}

func TestLocalReportAddress(t *testing.T) {
	for bind, dest := range map[string]string{
		"0.0.0.0:7701":   "127.0.0.1:7701",
		"[::]:7701":      "[::1]:7701",
		"192.0.2.1:7701": "192.0.2.1:7701",
	} {
		env := buildEnv(model.WorkerExecRequest{ExecutionID: "sample"}, bind, "", "", "", "tok123")
		want := "TARMAC_REPORT_URL=http://" + dest + "/report/sample?token=tok123"
		if !slices.Contains(env, want) {
			t.Errorf("bind %q missing %q", bind, want)
		}
	}
}

func TestPythonPathIsPerExecution(t *testing.T) {
	srv, url := startTestServer(t, "python-path", time.Second)
	existing := t.TempDir()
	for i, inject := range []bool{false, true, false} {
		id := fmt.Sprintf("py-%d", i)
		dir := t.TempDir()
		req := model.WorkerExecRequest{StorageID: srv.storageID(""), JobID: id, ExecutionID: id, OutputDir: dir, InjectPython: inject,
			Env:     map[string]string{"PYTHONPATH": existing},
			Command: []string{`printf '%s' "$PYTHONPATH" > "$TARMAC_OUTPUT_DIR/path"`}}
		resp := doAuthReq(t, "POST", url+"/exec", "python-path", req)
		resp.Body.Close()
		if resp.StatusCode >= 300 {
			t.Fatal(resp.StatusCode)
		}
		waitExecCompleted(t, url, "python-path", id)
		data, err := os.ReadFile(filepath.Join(dir, "path"))
		if err != nil {
			t.Fatal(err)
		}
		paths := filepath.SplitList(string(data))
		if !inject {
			if string(data) != existing {
				t.Fatalf("default job changed PYTHONPATH to %q", data)
			}
			continue
		}
		if len(paths) != 2 || paths[0] != existing {
			t.Fatalf("lost project import path: %q", data)
		}
		if _, err := os.Stat(paths[1]); !os.IsNotExist(err) {
			t.Fatalf("SDK directory left behind: %s (%v)", paths[1], err)
		}
	}
}

func TestRuntimeEnvVarsAndTmpDirCleanup(t *testing.T) {
	srv, url := startTestServer(t, "runtime-env", time.Second)
	dir := t.TempDir()
	req := model.WorkerExecRequest{
		StorageID:   srv.storageID(""),
		JobID:       "j-env",
		BatchID:     "b-env",
		JobName:     "run",
		ExecutionID: "exec-env-1",
		NodeID:      "carlaw",
		Project:     "vision",
		Attempt:     2,
		OutputDir:   dir,
		Command: []string{`set -e
test -d "$TARMAC_TMPDIR"
printf 'scratch' > "$TARMAC_TMPDIR/note.txt"
printf '%s\n%s\n%s\n%s\n%s\n%s\n' \
  "$TARMAC_EXECUTION_ID" "$TARMAC_ATTEMPT" "$TARMAC_NODE_ID" \
  "$TARMAC_PROJECT" "$TARMAC_GPUS" "$TARMAC_TMPDIR" > "$TARMAC_OUTPUT_DIR/env.txt"`},
	}
	resp := doAuthReq(t, "POST", url+"/exec", "runtime-env", req)
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		t.Fatalf("exec failed: %d", resp.StatusCode)
	}
	waitExecCompleted(t, url, "runtime-env", "exec-env-1")
	raw, err := os.ReadFile(filepath.Join(dir, "env.txt"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 6 {
		t.Fatalf("unexpected lines: %q", lines)
	}
	if lines[0] != "exec-env-1" || lines[1] != "2" || lines[2] != "carlaw" || lines[3] != "vision" || lines[4] != "0" {
		t.Fatalf("unexpected runtime env values: %q", lines)
	}
	tmpDir := lines[5]
	if !strings.HasPrefix(tmpDir, filepath.Join(srv.cfg.DataDir, "tmp")+string(filepath.Separator)) {
		t.Fatalf("expected TARMAC_TMPDIR under worker dataDir/tmp, got %q", tmpDir)
	}
	if _, err := os.Stat(tmpDir); !os.IsNotExist(err) {
		t.Fatalf("expected TARMAC_TMPDIR %q to be removed after exit, err=%v", tmpDir, err)
	}
}

func TestFilesAndLogsSurviveWorkerRestart(t *testing.T) {
	dataDir := t.TempDir()
	start := func() (*Server, string, func()) {
		srv, err := NewServer(Config{
			ListenAddr: "127.0.0.1:0",
			Token:      "tok-restart",
			Password:   "pw-restart",
			DataDir:    dataDir,
			NvidiaSMI:  "/nonexistent/nvidia-smi",
		})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = srv.Start(ctx)
		}()
		var addr string
		for i := 0; i < 50; i++ {
			if a := srv.ListenAddr(); a != "" && !strings.HasSuffix(a, ":0") {
				addr = a
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if addr == "" {
			cancel()
			t.Fatal("worker failed to bind")
		}
		return srv, "http://" + addr, func() {
			cancel()
			<-done
		}
	}

	srv1, url1, stop1 := start()
	// Run one default-owner job and one enrolled-owner job.
	defaultOut := filepath.Join(dataDir, "jobs", "b1", "uniform-delayed")
	resp := doAuthReq(t, "POST", url1+"/exec", "tok-restart", model.WorkerExecRequest{
		StorageID:   srv1.storageID(""),
		JobID:       "j1",
		BatchID:     "b1",
		JobName:     "uniform-delayed",
		ExecutionID: "exec-default-1",
		OutputDir:   defaultOut,
		Command:     []string{`printf 'hello-default\n'; printf 'weights' > "$TARMAC_OUTPUT_DIR/best_ckpt.pth"`},
	})
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		stop1()
		t.Fatalf("default exec failed: %d", resp.StatusCode)
	}
	waitExecCompleted(t, url1, "tok-restart", "exec-default-1")
	ack := doAuthReq(t, "POST", url1+"/ack/exec-default-1", "tok-restart", nil)
	ack.Body.Close()

	enroll := func(clientID string) string {
		r := doAuthReq(t, "POST", url1+"/enroll", "", model.WorkerEnrollRequest{ClientID: clientID, Password: "pw-restart"})
		defer r.Body.Close()
		var out model.WorkerEnrollResponse
		if err := json.NewDecoder(r.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out.Token
	}
	aliceTok := enroll("alice")
	bobTok := enroll("bob")

	resp = doAuthReq(t, "POST", url1+"/exec", aliceTok, model.WorkerExecRequest{
		StorageID:   srv1.storageID("alice"),
		JobID:       "j2",
		BatchID:     "b-alice",
		JobName:     "run",
		ExecutionID: "exec-alice-1",
		OutputDir:   filepath.Join("jobs", "b-alice", "run"),
		Command:     []string{`printf 'hello-alice\n'; printf 'ok' > "$TARMAC_OUTPUT_DIR/result.json"`},
	})
	resp.Body.Close()
	if resp.StatusCode >= 300 {
		stop1()
		t.Fatalf("alice exec failed: %d", resp.StatusCode)
	}
	waitExecCompleted(t, url1, aliceTok, "exec-alice-1")
	ack = doAuthReq(t, "POST", url1+"/ack/exec-alice-1", aliceTok, nil)
	ack.Body.Close()

	// Stop worker 1 and start a fresh worker 2 on the same dataDir.
	stop1()
	_, url2, stop2 := start()
	defer stop2()

	// Default job files and logs must still be accessible.
	fResp := doAuthReq(t, "GET", url2+"/files/exec-default-1?list=1", "tok-restart", nil)
	defer fResp.Body.Close()
	if fResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 listing default job files after restart, got %d", fResp.StatusCode)
	}
	var listing model.WorkerFilesListResponse
	if err := json.NewDecoder(fResp.Body).Decode(&listing); err != nil {
		t.Fatal(err)
	}
	foundCkpt := false
	for _, e := range listing.Entries {
		if e.Name == "best_ckpt.pth" {
			foundCkpt = true
		}
	}
	if !foundCkpt {
		t.Fatalf("expected best_ckpt.pth in restarted listing, got %+v", listing.Entries)
	}

	lResp := doAuthReq(t, "GET", url2+"/logs/exec-default-1", "tok-restart", nil)
	defer lResp.Body.Close()
	var logs model.WorkerLogsResponse
	if err := json.NewDecoder(lResp.Body).Decode(&logs); err != nil || !strings.Contains(logs.Data, "hello-default") {
		t.Fatalf("expected recovered default logs, got %+v (%v)", logs, err)
	}

	// Enrolled owner isolation must still hold after restart.
	aliceFiles := doAuthReq(t, "GET", url2+"/files/exec-alice-1?list=1", aliceTok, nil)
	aliceFiles.Body.Close()
	if aliceFiles.StatusCode != http.StatusOK {
		t.Fatalf("expected alice 200 after restart, got %d", aliceFiles.StatusCode)
	}
	bobFiles := doAuthReq(t, "GET", url2+"/files/exec-alice-1?list=1", bobTok, nil)
	bobFiles.Body.Close()
	if bobFiles.StatusCode != http.StatusForbidden {
		t.Fatalf("expected bob 403 after restart, got %d", bobFiles.StatusCode)
	}
}
