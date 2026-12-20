package worker

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestResourceBusyLiveProcessFDAndSiblingAllowed(t *testing.T) {
	base := t.TempDir()
	s, err := NewServer(Config{DataDir: base, Token: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	projRoot := filepath.Join(base, "resources", "projects", "myproj")
	doraDir := filepath.Join(projRoot, "dora_cache")
	gazeDir := filepath.Join(projRoot, "gaze_cache")
	if err := os.MkdirAll(doraDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(gazeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	doraFile := filepath.Join(doraDir, "weights.bin")
	if err := os.WriteFile(doraFile, []byte("weights"), 0o600); err != nil {
		t.Fatal(err)
	}
	gazeFile := filepath.Join(gazeDir, "frames.bin")
	if err := os.WriteFile(gazeFile, []byte("frames"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Start a real subprocess holding an open file descriptor on dora_cache/weights.bin
	// without mentioning dora_cache anywhere in its recorded Command/Env.
	ready := filepath.Join(base, "ready")
	cmd := exec.Command("sh", "-c", `exec 3<"$1"; touch "$2"; sleep 30`, "_", doraFile, ready)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
	}()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if _, err := os.Stat(ready); err != nil {
		t.Fatal("subprocess did not open target file in time")
	}

	s.execs["dora-run"] = &execution{
		pid:  cmd.Process.Pid,
		pgid: cmd.Process.Pid,
		req: model.WorkerExecRequest{
			JobID:   "j-dora",
			Project: "myproj",
			Command: []string{"python", "train_dora.py"},
		},
	}

	if holder, busy := s.resourceBusy("", doraDir, projRoot); !busy || holder != "j-dora" {
		t.Fatalf("expected dora_cache dir to be busy by j-dora, got (%q, %v)", holder, busy)
	}
	if holder, busy := s.resourceBusy("", doraFile, projRoot); !busy || holder != "j-dora" {
		t.Fatalf("expected dora_cache/weights.bin to be busy by j-dora, got (%q, %v)", holder, busy)
	}
	if holder, busy := s.resourceBusy("", gazeDir, projRoot); busy {
		t.Fatalf("unrelated gaze_cache dir should not be busy, got (%q, %v)", holder, busy)
	}
	if holder, busy := s.resourceBusy("", gazeFile, projRoot); busy {
		t.Fatalf("unrelated gaze_cache file should not be busy, got (%q, %v)", holder, busy)
	}

	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	_ = cmd.Wait()

	if holder, busy := s.resourceBusy("", doraDir, projRoot); busy {
		t.Fatalf("exited process should no longer hold dora_cache, got (%q, %v)", holder, busy)
	}
}
