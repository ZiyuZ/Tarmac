//go:build linux

package worker

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"golang.org/x/sys/unix"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == SandboxExecArg {
		if err := RunSandboxExec(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(126)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func landlockAvailable() bool {
	abi, _, errno := unix.Syscall(
		unix.SYS_LANDLOCK_CREATE_RULESET,
		0,
		0,
		uintptr(unix.LANDLOCK_CREATE_RULESET_VERSION),
	)
	return errno == 0 && abi >= 1
}

func TestLandlockRestrictWrites(t *testing.T) {
	if !landlockAvailable() {
		t.Skip("Linux Landlock is not available on this kernel")
	}

	const tok = "sandbox-tok"
	srv, baseURL := startTestServer(t, tok, time.Second)
	dataDir := srv.cfg.DataDir

	workDir := filepath.Join(dataDir, "workspaces", "sandbox-proj")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "input.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "leaked.txt")
	workLeakFile := filepath.Join(workDir, "leaked.txt")

	script := strings.Join([]string{
		`set -e`,
		`test "$(cat input.txt)" = "hello"`,
		`echo ok > "$TARMAC_OUTPUT_DIR/out.txt"`,
		`echo ok > "$TARMAC_TMPDIR/tmp.txt"`,
		`echo ok > "$TMPDIR/tmpdir.txt"`,
		`echo ok > "$TARMAC_PROJECT_RESOURCES_DIR/proj_res.txt"`,
		`echo ok > "$TARMAC_RESOURCES_DIR/shared_res.txt"`,
		`if (echo bad > "$WORK_LEAK") 2>/dev/null; then echo "ERROR: wrote to workdir"; exit 11; fi`,
		`if (echo bad > "$OUTSIDE_LEAK") 2>/dev/null; then echo "ERROR: wrote outside"; exit 12; fi`,
	}, "\n")

	execReq := model.WorkerExecRequest{
		StorageID:      srv.storageID(""),
		ExecutionID:    "exec-sandbox-1",
		JobID:          "job-sandbox-1",
		BatchID:        "batch-sandbox",
		JobName:        "sandbox-check",
		Project:        "sandbox-proj",
		RestrictWrites: true,
		WorkDir:        "workspaces/sandbox-proj",
		OutputDir:      "jobs/batch-sandbox/job-sandbox-1",
		Command:        []string{script},
		Env: map[string]string{
			"WORK_LEAK":    workLeakFile,
			"OUTSIDE_LEAK": outsideFile,
		},
	}

	resp := doAuthReq(t, http.MethodPost, baseURL+"/exec", tok, execReq)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /exec status = %d, want 201", resp.StatusCode)
	}

	summary := waitExecCompleted(t, baseURL, tok, "exec-sandbox-1")
	if summary.ExitCode == nil || *summary.ExitCode != 0 {
		logResp := doAuthReq(t, http.MethodGet, baseURL+"/logs/exec-sandbox-1", tok, nil)
		logBody, _ := io.ReadAll(logResp.Body)
		logResp.Body.Close()
		t.Fatalf("sandboxed job failed: summary=%+v logs=%s", summary, string(logBody))
	}

	if _, err := os.Stat(workLeakFile); !os.IsNotExist(err) {
		t.Fatalf("expected %s not to exist", workLeakFile)
	}
	if _, err := os.Stat(outsideFile); !os.IsNotExist(err) {
		t.Fatalf("expected %s not to exist", outsideFile)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "jobs/batch-sandbox/job-sandbox-1/out.txt")); err != nil {
		t.Fatalf("expected output file to exist: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "resources/projects/sandbox-proj/proj_res.txt")); err != nil {
		t.Fatalf("expected project resource file to exist: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "resources/shared/shared_res.txt")); err != nil {
		t.Fatalf("expected shared resource file to exist: %v", err)
	}

	// Verify RestrictWrites=false still allows writing to WorkDir.
	unrestrictedFile := filepath.Join(workDir, "unrestricted.txt")
	execReq2 := model.WorkerExecRequest{
		StorageID:      srv.storageID(""),
		ExecutionID:    "exec-sandbox-2",
		JobID:          "job-sandbox-2",
		BatchID:        "batch-sandbox",
		JobName:        "unrestricted-check",
		Project:        "sandbox-proj",
		RestrictWrites: false,
		WorkDir:        "workspaces/sandbox-proj",
		OutputDir:      "jobs/batch-sandbox/job-sandbox-2",
		Command:        []string{`echo allowed > "$UNRESTRICTED"`},
		Env:            map[string]string{"UNRESTRICTED": unrestrictedFile},
	}
	resp2 := doAuthReq(t, http.MethodPost, baseURL+"/exec", tok, execReq2)
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusCreated {
		t.Fatalf("POST /exec unrestricted status = %d, want 201", resp2.StatusCode)
	}
	waitExecCompleted(t, baseURL, tok, "exec-sandbox-2")
	if _, err := os.Stat(unrestrictedFile); err != nil {
		t.Fatalf("expected unrestricted file to exist: %v", err)
	}
}

func TestLandlockBlocksEscapesAndCustomPath(t *testing.T) {
	if !landlockAvailable() {
		t.Skip("Linux Landlock is not available on this kernel")
	}

	const tok = "sandbox-escape-tok"
	srv, baseURL := startTestServer(t, tok, time.Second)
	dataDir := srv.cfg.DataDir

	workDir := filepath.Join(dataDir, "workspaces", "escape-proj")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	outsideDir := t.TempDir()
	// Attempt symlink escape via WorkDir/.venv -> outsideDir.
	if err := os.Symlink(outsideDir, filepath.Join(workDir, ".venv")); err != nil {
		t.Fatal(err)
	}

	escapeViaUV := filepath.Join(outsideDir, "via-uv.txt")
	escapeViaVenv := filepath.Join(workDir, ".venv", "via-venv.txt")

	script := strings.Join([]string{
		`set -e`,
		`echo ok > "$TARMAC_OUTPUT_DIR/ok.txt"`,
		`if (echo bad > "$ESCAPE_UV") 2>/dev/null; then exit 21; fi`,
		`if (echo bad > "$ESCAPE_VENV") 2>/dev/null; then exit 22; fi`,
	}, "\n")

	execReq := model.WorkerExecRequest{
		StorageID:      srv.storageID(""),
		ExecutionID:    "exec-escape-1",
		JobID:          "job-escape-1",
		BatchID:        "batch-escape",
		JobName:        "escape-check",
		Project:        "escape-proj",
		RestrictWrites: true,
		WorkDir:        "workspaces/escape-proj",
		OutputDir:      "jobs/batch-escape/job-escape-1",
		Command:        []string{script},
		Env: map[string]string{
			"UV_CACHE_DIR": outsideDir,
			"PATH":         "/nonexistent-dir-only",
			"ESCAPE_UV":    escapeViaUV,
			"ESCAPE_VENV":  escapeViaVenv,
		},
	}

	resp := doAuthReq(t, http.MethodPost, baseURL+"/exec", tok, execReq)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /exec status = %d, want 201", resp.StatusCode)
	}

	summary := waitExecCompleted(t, baseURL, tok, "exec-escape-1")
	if summary.ExitCode == nil || *summary.ExitCode != 0 {
		logResp := doAuthReq(t, http.MethodGet, baseURL+"/logs/exec-escape-1", tok, nil)
		logBody, _ := io.ReadAll(logResp.Body)
		logResp.Body.Close()
		t.Fatalf("escape check job failed: summary=%+v logs=%s", summary, string(logBody))
	}
	if _, err := os.Stat(escapeViaUV); !os.IsNotExist(err) {
		t.Fatalf("UV_CACHE_DIR escape succeeded: %s exists", escapeViaUV)
	}
	if _, err := os.Stat(filepath.Join(outsideDir, "via-venv.txt")); !os.IsNotExist(err) {
		t.Fatalf(".venv symlink escape succeeded: %s exists", escapeViaVenv)
	}

	// Verify a failing blocked write sets WriteRestricted=true on the worker summary.
	failReq := model.WorkerExecRequest{
		StorageID:      srv.storageID(""),
		ExecutionID:    "exec-escape-fail",
		JobID:          "job-escape-fail",
		BatchID:        "batch-escape",
		JobName:        "escape-fail",
		Project:        "escape-proj",
		RestrictWrites: true,
		WorkDir:        "workspaces/escape-proj",
		OutputDir:      "jobs/batch-escape/job-escape-fail",
		Command:        []string{`echo bad > "$WORK_LEAK"`},
		Env:            map[string]string{"WORK_LEAK": filepath.Join(workDir, "blocked.txt")},
	}
	resp2 := doAuthReq(t, http.MethodPost, baseURL+"/exec", tok, failReq)
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusCreated {
		t.Fatalf("POST /exec fail case status = %d, want 201", resp2.StatusCode)
	}
	failSummary := waitExecCompleted(t, baseURL, tok, "exec-escape-fail")
	if failSummary.ExitCode == nil || *failSummary.ExitCode == 0 {
		t.Fatalf("expected non-zero exit code, got %+v", failSummary)
	}
	if !failSummary.WriteRestricted {
		t.Fatalf("expected WriteRestricted=true on permission-denied failure, got %+v", failSummary)
	}
}
