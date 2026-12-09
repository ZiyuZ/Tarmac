package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/controller"
	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/notify"
	"github.com/ZiyuZ/Tarmac/internal/store"
	"github.com/ZiyuZ/Tarmac/internal/syncer"
	"github.com/ZiyuZ/Tarmac/internal/transport"
	"github.com/ZiyuZ/Tarmac/internal/worker"
	"github.com/ZiyuZ/Tarmac/web"
)

func startCLIEnv(t *testing.T) string {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())

	workerDir := t.TempDir()
	ctrlDir := t.TempDir()

	st, err := store.Open(filepath.Join(ctrlDir, "tarmac.db"))
	if err != nil {
		t.Fatal(err)
	}

	tm := transport.NewManager(transport.ManagerConfig{
		LocalLauncher: func(lCtx context.Context, node *model.Node) (string, func() error, error) {
			srv, err := worker.NewServer(worker.Config{
				ListenAddr:        "127.0.0.1:0",
				Token:             node.Token,
				DataDir:           node.DataDir,
				NvidiaSMI:         "/nonexistent",
				CancelGracePeriod: 200 * time.Millisecond,
			})
			if err != nil {
				return "", nil, err
			}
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

	ctrl := controller.New(controller.Config{
		ListenAddr:    "127.0.0.1:0",
		DataDir:       ctrlDir,
		PollInterval:  40 * time.Millisecond,
		StaticHandler: web.Handler(),
	}, st, tm, syncer.New(""), notify.NewEngine(st, nil))

	errCh := make(chan error, 1)
	go func() { errCh <- ctrl.Start(ctx) }()

	var serverURL string
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		addr := ctrl.ListenAddr()
		if addr != "" && !strings.HasSuffix(addr, ":0") {
			serverURL = "http://" + addr
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if serverURL == "" {
		cancel()
		t.Fatalf("controller bind timeout")
	}

	t.Cleanup(func() {
		cancel()
		<-errCh
		_ = st.Close()
	})

	// Register and start local node via CLI `node add` & `node start`.
	runCLI(t, "node", "add", "--server", serverURL, "--id", "local", "--kind", "local", "--work-root", workerDir, "--data-dir", workerDir, "--default")
	runCLI(t, "node", "start", "--server", serverURL, "local")

	return serverURL
}

func runCLI(t *testing.T, args ...string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Run(args, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("cli %v failed (code=%d): stderr=%s stdout=%s", args, code, stderr.String(), stdout.String())
	}
	return stdout.String()
}

func TestCLIEndToEndWorkflow(t *testing.T) {
	serverURL := startCLIEnv(t)

	// Verify embedded Web UI placeholder is served at /.
	resp, err := http.Get(serverURL + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for embedded web UI, got %d", resp.StatusCode)
	}

	// 1. tarmac run --json
	out := runCLI(t,
		"run", "--server", serverURL,
		"--batch", "cli-b1",
		"--name", "hello",
		"--gpus", "0",
		"--json",
		"--",
		`echo "cli-log-ok" && mkdir -p "$TARMAC_ARTIFACTS_DIR" && echo "art1" > "$TARMAC_ARTIFACTS_DIR/res.txt"`,
	)
	var job model.Job
	if err := json.Unmarshal([]byte(out), &job); err != nil {
		t.Fatalf("unmarshal run output: %v (%s)", err, out)
	}

	// Wait for job to succeed via status --json.
	deadline := time.Now().Add(5 * time.Second)
	var succeeded bool
	for time.Now().Before(deadline) {
		stOut := runCLI(t, "status", "--server", serverURL, "--json")
		var st struct {
			Jobs []*model.Job `json:"jobs"`
		}
		if err := json.Unmarshal([]byte(stOut), &st); err == nil {
			for _, j := range st.Jobs {
				if j.ID == job.ID && j.Status == model.JobStatusSucceeded {
					succeeded = true
					break
				}
			}
		}
		if succeeded {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if !succeeded {
		t.Fatalf("job %s did not succeed in time", job.ID)
	}

	// 2. tarmac show --json
	showOut := runCLI(t, "show", "--server", serverURL, "--json", job.ID)
	if !strings.Contains(showOut, `"hello"`) {
		t.Fatalf("unexpected show output: %s", showOut)
	}

	// 3. tarmac logs
	logsOut := runCLI(t, "logs", "--server", serverURL, job.ID)
	if !strings.Contains(logsOut, "cli-log-ok") {
		t.Fatalf("unexpected logs output: %q", logsOut)
	}

	// 4. tarmac pull
	pullDir := t.TempDir()
	runCLI(t, "pull", "--server", serverURL, "-o", pullDir, job.ID)
	if b, err := os.ReadFile(filepath.Join(pullDir, "res.txt")); err != nil || strings.TrimSpace(string(b)) != "art1" {
		t.Fatalf("unexpected pulled file: err=%v content=%q", err, string(b))
	}

	// 5. tarmac submit (YAML) + cancel + retry + archive
	yamlPath := filepath.Join(t.TempDir(), "batch.yaml")
	yamlContent := `batch_id: cli-b2
jobs:
  - name: sleeper
    command: ["sleep 30"]
    gpus: 0
`
	if err := os.WriteFile(yamlPath, []byte(yamlContent), 0o644); err != nil {
		t.Fatal(err)
	}
	subOut := runCLI(t, "submit", "--server", serverURL, "--json", yamlPath)
	var subResp struct {
		BatchID string       `json:"batch_id"`
		Jobs    []*model.Job `json:"jobs"`
	}
	if err := json.Unmarshal([]byte(subOut), &subResp); err != nil || len(subResp.Jobs) != 1 {
		t.Fatalf("unexpected submit output: %s", subOut)
	}
	sleeperID := subResp.Jobs[0].ID

	// Cancel sleeper, then retry, then cancel again, then archive batch.
	runCLI(t, "cancel", "--server", serverURL, sleeperID)
	runCLI(t, "retry", "--server", serverURL, sleeperID)
	runCLI(t, "cancel", "--server", serverURL, sleeperID)
	runCLI(t, "archive", "--server", serverURL, "cli-b2")

	// 6. node list --json (also testing global --server before subcommand)
	nodeOut := runCLI(t, "--server", serverURL, "node", "list", "--json")
	if !strings.Contains(nodeOut, `"local"`) {
		t.Fatalf("unexpected node list: %s", nodeOut)
	}

	// 7. tarmac export (YAML and JSON) with global --server
	expYAML := runCLI(t, "--server", serverURL, "export", "cli-b1")
	if !strings.Contains(expYAML, "batch_id: cli-b1") || !strings.Contains(expYAML, "name: hello") {
		t.Fatalf("unexpected export yaml: %s", expYAML)
	}
	expJSON := runCLI(t, "--server", serverURL, "export", "--format", "json", "cli-b1")
	if !strings.Contains(expJSON, `"batch_id": "cli-b1"`) {
		t.Fatalf("unexpected export json: %s", expJSON)
	}
}

func TestCLISkillAndHelpFlags(t *testing.T) {
	// Root help: -h, --help, help
	for _, args := range [][]string{{"-h"}, {"--help"}, {"help"}} {
		out := runCLI(t, args...)
		if !strings.Contains(out, "tarmac skill") {
			t.Fatalf("%v output missing 'tarmac skill': %s", args, out)
		}
		if strings.Contains(out, "GPU job queue") {
			t.Fatalf("%v output should not emphasize GPU job queue: %s", args, out)
		}
	}

	// Subcommand help: node -h, skill -h, run -h, help run
	for _, args := range [][]string{
		{"node", "-h"},
		{"node", "--help"},
		{"skill", "-h"},
		{"run", "-h"},
		{"help", "run"},
		{"help", "node"},
	} {
		var stdout, stderr bytes.Buffer
		code := Run(args, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("cli %v failed (code=%d): stderr=%s stdout=%s", args, code, stderr.String(), stdout.String())
		}
	}

	// tarmac skill prints embedded SKILL.md
	skillOut := runCLI(t, "skill")
	if !strings.HasPrefix(skillOut, "---\nname: tarmac\n") {
		t.Fatalf("unexpected skill output header: %q", skillOut[:min(60, len(skillOut))])
	}
	if !strings.Contains(skillOut, "TARMAC_REPORT_URL") {
		t.Fatalf("skill output missing TARMAC_REPORT_URL")
	}

	// tarmac skill install -d <tmp>
	tmpDir := t.TempDir()
	instOut := runCLI(t, "skill", "install", "-d", tmpDir)
	expectedPath := filepath.Join(tmpDir, "tarmac", "SKILL.md")
	if !strings.Contains(instOut, "Installed "+expectedPath) {
		t.Fatalf("unexpected install output: %s", instOut)
	}
	data, err := os.ReadFile(expectedPath)
	if err != nil {
		t.Fatalf("read installed skill: %v", err)
	}
	if string(data) != skillOut {
		t.Fatalf("installed skill content mismatch")
	}

	// Re-install targeting <tmp>/tarmac directly with -j should not nest tarmac/tarmac
	reinstOut := runCLI(t, "skill", "install", "-d", filepath.Join(tmpDir, "tarmac"), "-j")
	var resp struct {
		Path    string `json:"path"`
		Updated bool   `json:"updated"`
	}
	if err := json.Unmarshal([]byte(reinstOut), &resp); err != nil {
		t.Fatalf("unmarshal reinstall json: %v (%s)", err, reinstOut)
	}
	if resp.Path != expectedPath || !resp.Updated {
		t.Fatalf("unexpected reinstall json: %+v", resp)
	}
}

func TestCLIShorthandFlags(t *testing.T) {
	serverURL := startCLIEnv(t)

	// Global -s + node ls -j
	nodeOut := runCLI(t, "-s", serverURL, "node", "ls", "-j")
	if !strings.Contains(nodeOut, `"local"`) {
		t.Fatalf("unexpected node ls -j output: %s", nodeOut)
	}

	// Global -s=... + status -j
	stOut := runCLI(t, "-s="+serverURL, "status", "-j")
	if !strings.Contains(stOut, `"nodes"`) {
		t.Fatalf("unexpected status -j output: %s", stOut)
	}

	// run with -s, -b, -n, -g, -r, -j
	runOut := runCLI(t, "run", "-s", serverURL, "-b", "short-b1", "-n", "short-job", "-g", "0", "-r", "0", "-j", "--", "echo", "ok")
	var job model.Job
	if err := json.Unmarshal([]byte(runOut), &job); err != nil {
		t.Fatalf("unmarshal run -j output: %v (%s)", err, runOut)
	}
	if job.BatchID != "short-b1" || job.Name != "short-job" || job.GPUs != 0 {
		t.Fatalf("unexpected job fields from short flags: %+v", job)
	}

	// export with -s and -f
	expOut := runCLI(t, "export", "-s", serverURL, "-f", "json", "short-b1")
	if !strings.Contains(expOut, `"batch_id": "short-b1"`) {
		t.Fatalf("unexpected export -f json output: %s", expOut)
	}
}
