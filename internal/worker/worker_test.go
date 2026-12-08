package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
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
	_, baseURL := startTestServer(t, "tok-abc", 0)
	outDir := filepath.Join(t.TempDir(), "job-out")

	// Use python3 or curl if available, otherwise test /report directly.
	reportCmd := `echo "line1:$TARMAC_JOB_ID:$CUDA_VISIBLE_DEVICES:$PYTHONUNBUFFERED"
echo "line2" >&2
mkdir -p "$TARMAC_ARTIFACTS_DIR"
echo "artifact-data" > "$TARMAC_ARTIFACTS_DIR/result.txt"
`
	if _, err := exec.LookPath("python3"); err == nil {
		reportCmd += `python3 -c 'import os, urllib.request; req = urllib.request.Request(os.environ["TARMAC_REPORT_URL"], data=b"{\"step\": 5, \"percent\": 50, \"metrics\": {\"loss\": 0.12}}", headers={"Content-Type": "application/json"}); urllib.request.urlopen(req).read()'` + "\n"
	} else if _, err := exec.LookPath("curl"); err == nil {
		reportCmd += `curl -sS -X POST -H "Content-Type: application/json" -d '{"step":5,"percent":50,"metrics":{"loss":0.12}}' "$TARMAC_REPORT_URL" >/dev/null` + "\n"
	}

	execReq := model.WorkerExecRequest{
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
	if _, err := exec.LookPath("python3"); err == nil {
		mResp := doAuthReq(t, "GET", baseURL+"/metrics/exec-1", "tok-abc", nil)
		var metrics []map[string]any
		_ = json.NewDecoder(mResp.Body).Decode(&metrics)
		mResp.Body.Close()
		if len(metrics) != 1 {
			t.Fatalf("expected 1 metric entry, got %d", len(metrics))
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
	_, baseURL := startTestServer(t, "tok-flock", 0)
	outDir := filepath.Join(t.TempDir(), "shared-out")

	resp := doAuthReq(t, "POST", baseURL+"/exec", "tok-flock", model.WorkerExecRequest{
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
		ExecutionID: "exec-lock-2",
		JobID:       "job-lock-2",
		Command:     []string{"echo hi"},
		OutputDir:   outDir,
	})
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 Conflict due to flock, got %d", resp2.StatusCode)
	}

	// Cancel first job to clean up quickly.
	cResp := doAuthReq(t, "POST", baseURL+"/cancel/exec-lock-1", "tok-flock", nil)
	cResp.Body.Close()
}

func TestCancelKillsProcessGroup(t *testing.T) {
	_, baseURL := startTestServer(t, "tok-cancel", 250*time.Millisecond)
	outDir := filepath.Join(t.TempDir(), "cancel-out")

	// Spawn a child process that traps SIGTERM (to also exercise SIGKILL escalation) and writes its PID.
	script := `trap '' TERM
sleep 30 &
CHILD=$!
echo $CHILD > "$TARMAC_OUTPUT_DIR/child.pid"
wait $CHILD
`
	resp := doAuthReq(t, "POST", baseURL+"/exec", "tok-cancel", model.WorkerExecRequest{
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

	cResp := doAuthReq(t, "POST", baseURL+"/cancel/exec-cancel-1", "tok-cancel", nil)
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
	_, baseURL := startTestServer(t, "tok-oom", 0)
	outDir := filepath.Join(t.TempDir(), "oom-out")

	resp := doAuthReq(t, "POST", baseURL+"/exec", "tok-oom", model.WorkerExecRequest{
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
