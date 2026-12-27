package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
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
	"github.com/ZiyuZ/Tarmac/skills"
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
	}, st, tm, syncer.New(), notify.NewEngine(st, nil))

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
	runCLI(t, "node", "add", "--address", serverURL, "--id", "local", "--kind", "local", "--work-root", workerDir, "--data-dir", workerDir, "--default")
	runCLI(t, "node", "start", "--address", serverURL, "local")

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

	// The controller should serve the embedded dashboard at /.
	resp, err := http.Get(serverURL + "/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("embedded dashboard: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}

	// 1. tarmac run (JSON by default)
	out := runCLI(t,
		"run", "--address", serverURL,
		"--batch", "cli-b1",
		"--name", "hello",
		"--gpus", "0",
		"--",
		`echo "cli-log-ok" && mkdir -p "$TARMAC_ARTIFACTS_DIR/results" && echo "art1" > "$TARMAC_ARTIFACTS_DIR/res.txt" && echo "art2" > "$TARMAC_ARTIFACTS_DIR/results/res.txt"`,
	)
	var job model.Job
	if err := json.Unmarshal([]byte(out), &job); err != nil {
		t.Fatalf("unmarshal run output: %v (%s)", err, out)
	}

	// Wait for job to succeed via status (JSON by default).
	deadline := time.Now().Add(5 * time.Second)
	var succeeded bool
	for time.Now().Before(deadline) {
		stOut := runCLI(t, "status", "--address", serverURL, job.ID)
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

	// 2. tarmac show (JSON by default)
	showOut := runCLI(t, "show", "--address", serverURL, job.ID)
	if !strings.Contains(showOut, `"hello"`) {
		t.Fatalf("unexpected show output: %s", showOut)
	}

	// 3. tarmac logs
	logsOut := runCLI(t, "logs", "--address", serverURL, job.ID)
	if !strings.Contains(logsOut, "cli-log-ok") {
		t.Fatalf("unexpected logs output: %q", logsOut)
	}

	// 4. tarmac pull
	pullDir := t.TempDir()
	runCLI(t, "pull", "--address", serverURL, "-o", pullDir, job.ID)
	if b, err := os.ReadFile(filepath.Join(pullDir, "res.txt")); err != nil || strings.TrimSpace(string(b)) != "art1" {
		t.Fatalf("unexpected pulled file: err=%v content=%q", err, string(b))
	}

	if b, err := os.ReadFile(filepath.Join(pullDir, "results", "res.txt")); err != nil || strings.TrimSpace(string(b)) != "art2" {
		t.Fatalf("unexpected nested file: err=%v content=%q", err, string(b))
	}
	if Run([]string{"pull", "-a", serverURL, "-o", pullDir, job.ID, "artifacts"}, io.Discard, io.Discard) == 0 {
		t.Fatal("downloaded a directory listing as a file")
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
	subOut := runCLI(t, "submit", "--address", serverURL, yamlPath)
	var subResp struct {
		BatchID string       `json:"batch_id"`
		Jobs    []*model.Job `json:"jobs"`
	}
	if err := json.Unmarshal([]byte(subOut), &subResp); err != nil || len(subResp.Jobs) != 1 {
		t.Fatalf("unexpected submit output: %s", subOut)
	}
	sleeperID := subResp.Jobs[0].ID

	// Cancel sleeper, then retry, then cancel again, then archive batch.
	cancelAndWait := func() {
		t.Helper()
		runCLI(t, "cancel", "--address", serverURL, sleeperID)
		// A job already accepted by the worker cancels asynchronously.
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			shown := runCLI(t, "show", "--address", serverURL, sleeperID)
			var result struct {
				Job model.Job `json:"job"`
			}
			if err := json.Unmarshal([]byte(shown), &result); err != nil {
				t.Fatal(err)
			}
			if result.Job.Status == model.JobStatusCancelled {
				return
			}
		}
		t.Fatal("sleeper was not cancelled")
	}
	cancelAndWait()
	runCLI(t, "retry", "--address", serverURL, sleeperID)
	cancelAndWait()
	runCLI(t, "archive", "--address", serverURL, "cli-b2")

	// 6. node list (JSON by default, also testing global --address before subcommand)
	nodeOut := runCLI(t, "--address", serverURL, "node", "list")
	if !strings.Contains(nodeOut, `"local"`) {
		t.Fatalf("unexpected node list: %s", nodeOut)
	}

	// 7. tarmac export (YAML and JSON) with global --address
	expYAML := runCLI(t, "--address", serverURL, "export", "cli-b1")
	if !strings.Contains(expYAML, "batch_id: cli-b1") || !strings.Contains(expYAML, "name: hello") {
		t.Fatalf("unexpected export yaml: %s", expYAML)
	}
	expJSON := runCLI(t, "--address", serverURL, "export", "--format", "json", "cli-b1")
	if !strings.Contains(expJSON, `"batch_id": "cli-b1"`) {
		t.Fatalf("unexpected export json: %s", expJSON)
	}

	for _, want := range []int{1, 0} {
		raw := runCLI(t, "--address", serverURL, "archive", "--completed")
		var result struct {
			Count int `json:"count"`
		}
		if err := json.Unmarshal([]byte(raw), &result); err != nil || result.Count != want {
			t.Fatalf("archive --completed expected %d, got %s", want, raw)
		}
	}

	// A preview must leave outputs intact, then only the approved batch disappears.
	var shown struct {
		Job model.Job `json:"job"`
	}
	if err := json.Unmarshal([]byte(showOut), &shown); err != nil || shown.Job.OutputDir == "" {
		t.Fatalf("missing output directory in show: %s", showOut)
	}
	preview := runCLI(t, "-a", serverURL, "purge", "cli-b1", "--dry-run", "-t")
	if _, err := os.Stat(shown.Job.OutputDir); err != nil || !strings.Contains(preview, "preview") {
		t.Fatalf("preview: %s, output: %v", preview, err)
	}
	purged := runCLI(t, "-a", serverURL, "purge", "--yes", "cli-b1")
	if _, err := os.Stat(shown.Job.OutputDir); !os.IsNotExist(err) || !strings.Contains(purged, `"status":"deleted"`) {
		t.Fatalf("purge: %s, output: %v", purged, err)
	}
	remaining := runCLI(t, "-a", serverURL, "purge", "--archived", "--dry-run")
	if strings.Contains(remaining, "cli-b1") || !strings.Contains(remaining, "cli-b2") {
		t.Fatalf("unexpected remaining archives: %s", remaining)
	}
}

func TestPullPreservesCheckpointOnWorkerDisconnect(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("path") == "saved/model.pt" {
			io.WriteString(w, "previous")
			return
		}
		w.Header().Set("Content-Length", "100000")
		w.Write(make([]byte, 65536))
	}))
	defer upstream.Close()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	job := &model.Job{ID: "j", Name: "train", BatchID: "b", Command: []string{"true"}, ExecutionID: "e", AssignedNode: "n"}
	if _, err := st.SubmitJobs(t.Context(), &model.Batch{ID: "b"}, []store.JobSubmission{{Job: job}}); err != nil {
		t.Fatal(err)
	}
	tm := transport.NewManager(transport.ManagerConfig{})
	tm.RegisterDirect(&model.Node{ID: "n"}, transport.NewHTTPWorkerClient(upstream.URL, "", nil))
	api := httptest.NewServer(controller.New(controller.Config{DataDir: dir}, st, tm, nil, nil).Handler())
	defer api.Close()

	runCLI(t, "pull", "j", "saved/model.pt", "-o", dir, "-a", api.URL)
	if Run([]string{"pull", "j", "model.pt", "-o", dir, "-a", api.URL}, io.Discard, io.Discard) == 0 {
		t.Fatal("interrupted worker download succeeded")
	}
	if data, err := os.ReadFile(filepath.Join(dir, "model.pt")); err != nil || string(data) != "previous" {
		t.Fatalf("previous checkpoint lost: %d bytes, err=%v", len(data), err)
	}
}

func TestCancelBatchPartialFailure(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"batch_id":"b","cancelled":1,"errors":["train: worker unavailable"]}`)
	}))
	defer api.Close()
	for _, mode := range []string{"--text", "--text=false"} {
		var out, stderr bytes.Buffer
		code := Run([]string{"cancel", "-a", api.URL, "--batch", "b", mode}, &out, &stderr)
		if code == 0 || !strings.Contains(stderr.String(), "worker unavailable") || !strings.Contains(out.String(), "cancelled") {
			t.Fatalf("partial cancellation reported incorrectly: %d %s %s", code, &out, &stderr)
		}
	}
}

func TestCLISkillAndHelpFlags(t *testing.T) {
	// Root help: -h, --help, help
	for _, args := range [][]string{{"-h"}, {"--help"}, {"help"}} {
		out := runCLI(t, args...)
		for _, command := range []string{"tarmac skill", "result", "compare", "diagnose", "python", "purge"} {
			if !strings.Contains(out, command) {
				t.Errorf("%v help missing %q", args, command)
			}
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
		{"help", "purge"},
	} {
		runCLI(t, args...)
	}

	t.Setenv("TARMAC_WORKER_TOKEN", "private-token")
	t.Setenv("TARMAC_WORKER_PASSWORD", "private-password")
	for _, args := range [][]string{{"worker", "--help"}, {"service", "install", "worker", "--help"}} {
		var help bytes.Buffer
		if Run(args, &help, &help) != 0 || !strings.Contains(help.String(), "-password") || strings.Contains(help.String(), "private-") {
			t.Fatalf("invalid or unredacted worker help for %v", args)
		}
	}

	// The CLI guide preserves the skill header and gives runnable follow-up commands.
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
	if string(data) != skills.TarmacSkill {
		t.Fatal("installation changed the bundled Markdown")
	}

	guides, err := skills.References.ReadDir("tarmac/references")
	if err != nil {
		t.Fatal(err)
	}
	for _, guide := range guides {
		topic := strings.TrimSuffix(guide.Name(), ".md")
		link := "references/" + guide.Name()
		if !strings.Contains(string(data), "]("+link+")") {
			t.Errorf("missing installed link for %s", topic)
		}
		installed, err := os.ReadFile(filepath.Join(tmpDir, "tarmac", link))
		if err != nil {
			t.Fatal(err)
		}
		original, err := skills.References.ReadFile("tarmac/" + link)
		if err != nil || len(installed) == 0 || !bytes.Equal(installed, original) {
			t.Fatalf("installed guide differs from bundled %s: %v", topic, err)
		}
		output := runCLI(t, "skill", topic)
		if strings.TrimSpace(output) == "" {
			t.Errorf("empty CLI guide for %s", topic)
		}
		checkSkillLinks(t, string(installed), output)
	}
	checkSkillLinks(t, string(data), skillOut)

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

func checkSkillLinks(t *testing.T, source, output string) {
	t.Helper()
	links := regexp.MustCompile(`\]\(((?:references/)?[^/()\s]+\.md)\)`)
	if links.MatchString(output) {
		t.Errorf("CLI guide still contains a relative link: %s", links.FindString(output))
	}
	for _, link := range links.FindAllStringSubmatch(source, -1) {
		file := filepath.Base(link[1])
		topic := strings.TrimSuffix(file, ".md")
		if _, err := skills.References.ReadFile("tarmac/references/" + file); err != nil {
			t.Errorf("broken skill link %q: %v", link[1], err)
		}
		if !strings.Contains(output, "`tarmac skill "+topic+"`") {
			t.Errorf("missing CLI command for %q", link[1])
		}
	}
}

func TestCLIShorthandFlags(t *testing.T) {
	serverURL := startCLIEnv(t)

	// Global -a + node ls (JSON by default) and -t (--text)
	nodeOut := runCLI(t, "-a", serverURL, "node", "ls")
	if !strings.Contains(nodeOut, `"local"`) {
		t.Fatalf("unexpected node ls output: %s", nodeOut)
	}
	nodeText := runCLI(t, "-a", serverURL, "node", "ls", "-t")
	if !strings.Contains(nodeText, "ID") || !strings.Contains(nodeText, "local") {
		t.Fatalf("unexpected node ls -t output: %s", nodeText)
	}

	// Global -a=... + status (JSON by default) and -t (--text)
	stOut := runCLI(t, "-a="+serverURL, "status")
	if !strings.Contains(stOut, `"nodes"`) {
		t.Fatalf("unexpected status output: %s", stOut)
	}
	stText := runCLI(t, "-a="+serverURL, "status", "--text")
	if !strings.Contains(stText, "NODES:") {
		t.Fatalf("unexpected status --text output: %s", stText)
	}

	// run with -a, -b, -n, -g, -r (JSON by default)
	runOut := runCLI(t, "run", "-a", serverURL, "-b", "short-b1", "-n", "short-job", "-g", "0", "-r", "0", "--", "echo", "ok")
	var job model.Job
	if err := json.Unmarshal([]byte(runOut), &job); err != nil {
		t.Fatalf("unmarshal run output: %v (%s)", err, runOut)
	}
	if job.BatchID != "short-b1" || job.Name != "short-job" || readSubmittedJob(t, serverURL, job.ID).GPUs != 0 {
		t.Fatalf("unexpected job fields from short flags: %+v", job)
	}

	// export with -a and -f
	expOut := runCLI(t, "export", "-a", serverURL, "-f", "json", "short-b1")
	if !strings.Contains(expOut, `"batch_id": "short-b1"`) {
		t.Fatalf("unexpected export -f json output: %s", expOut)
	}
}

func TestCLIDirectWorkerEnrollAndReorder(t *testing.T) {
	serverURL := startCLIEnv(t)

	// Start a standalone Direct Worker with password enrollment enabled.
	wDataDir := t.TempDir()
	wSrv, err := worker.NewServer(worker.Config{
		ListenAddr:        "127.0.0.1:0",
		Token:             "direct-admin-tok",
		Password:          "join-pass-123",
		DataDir:           wDataDir,
		NvidiaSMI:         "/nonexistent",
		MaxCPUJobs:        1,
		CancelGracePeriod: 150 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	wCtx, wCancel := context.WithCancel(context.Background())
	wDone := make(chan error, 1)
	go func() { wDone <- wSrv.Start(wCtx) }()
	t.Cleanup(func() { wCancel(); <-wDone })

	var workerURL string
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if addr := wSrv.ListenAddr(); addr != "" && !strings.HasSuffix(addr, ":0") {
			workerURL = "http://" + addr
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if workerURL == "" {
		t.Fatalf("direct worker bind timeout")
	}

	// Add direct node using password enrollment (no token passed!) and start it.
	runCLI(t, "node", "add", "-a", serverURL, "--id", "shared-w1", "--kind", "direct", "--url", workerURL, "--password", "join-pass-123")
	runCLI(t, "node", "start", "-a", serverURL, "shared-w1")

	// Verify node list shows direct node URL.
	listOut := runCLI(t, "node", "ls", "-a", serverURL)
	if !strings.Contains(listOut, "shared-w1") || !strings.Contains(listOut, workerURL) {
		t.Fatalf("expected shared-w1 with %s in node list: %s", workerURL, listOut)
	}

	// Pause node so jobs stay queued, then test tarmac reorder --front.
	runCLI(t, "node", "pause", "-a", serverURL, "shared-w1")
	runCLI(t, "run", "-a", serverURL, "-b", "ro-b1", "-n", "j1", "--node", "shared-w1", "--", "echo", "j1")
	out2 := runCLI(t, "run", "-a", serverURL, "-b", "ro-b1", "-n", "j2", "--node", "shared-w1", "--", "echo", "j2")
	var j2 model.Job
	_ = json.Unmarshal([]byte(out2), &j2)

	roOut := runCLI(t, "reorder", "-a", serverURL, "--front", j2.ID)
	if !strings.Contains(roOut, j2.ID) {
		t.Fatalf("unexpected reorder output: %s", roOut)
	}

	// Resume node and verify j2 runs and succeeds on the direct worker.
	runCLI(t, "node", "resume", "-a", serverURL, "shared-w1")
	deadline = time.Now().Add(5 * time.Second)
	j2OK := false
	for time.Now().Before(deadline) {
		showOut := runCLI(t, "show", "-a", serverURL, j2.ID)
		if strings.Contains(showOut, `"status":"succeeded"`) {
			j2OK = true
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if !j2OK {
		t.Fatalf("expected j2 to succeed on direct worker")
	}
}

func TestCLISubmitStrictParsingAndNodeField(t *testing.T) {
	var reqCount int
	var lastPayload struct {
		BatchID string `json:"batch_id"`
		Jobs    []struct {
			Name    string   `json:"name"`
			Command []string `json:"command"`
			Node    string   `json:"node"`
		} `json:"jobs"`
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqCount++
		if err := json.NewDecoder(r.Body).Decode(&lastPayload); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"batch_id":"b-test","jobs":[{"id":"j-1","batch_id":"b-test","name":"step-1","status":"queued"}]}`))
	}))
	defer srv.Close()

	dir := t.TempDir()

	// 1. YAML with `node: carla` forwards `node: "carla"` in the submit payload.
	yamlOK := filepath.Join(dir, "ok.yaml")
	if err := os.WriteFile(yamlOK, []byte("batch_id: b-test\njobs:\n  - name: step-1\n    command: [\"echo\", \"hi\"]\n    node: carla\n    gpus: 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runCLI(t, "submit", "-a", srv.URL, yamlOK)
	if reqCount != 1 || len(lastPayload.Jobs) != 1 || lastPayload.Jobs[0].Node != "carla" {
		t.Fatalf("YAML submit did not forward node=carla: count=%d payload=%+v", reqCount, lastPayload)
	}

	// 2. JSON with `"node": "carla"` forwards `node: "carla"` in the submit payload.
	jsonOK := filepath.Join(dir, "ok.json")
	if err := os.WriteFile(jsonOK, []byte(`{"batch_id":"b-test","jobs":[{"name":"step-1","command":["echo","hi"],"node":"carla","gpus":0}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	runCLI(t, "submit", "-a", srv.URL, jsonOK)
	if reqCount != 2 || len(lastPayload.Jobs) != 1 || lastPayload.Jobs[0].Node != "carla" {
		t.Fatalf("JSON submit did not forward node=carla: count=%d payload=%+v", reqCount, lastPayload)
	}

	// 3. YAML with unknown field fails before sending any HTTP request and names the field.
	yamlBad := filepath.Join(dir, "bad.yaml")
	if err := os.WriteFile(yamlBad, []byte("batch_id: b-test\njobs:\n  - name: step-1\n    command: [\"echo\"]\n    node_id: carla\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errBuf bytes.Buffer
	if code := Run([]string{"submit", "-a", srv.URL, yamlBad}, &out, &errBuf); code == 0 {
		t.Fatalf("expected error for unknown YAML field, got exit 0")
	}
	if !strings.Contains(errBuf.String(), "node_id") {
		t.Fatalf("expected error to mention unknown field 'node_id', got: %s", errBuf.String())
	}
	if reqCount != 2 {
		t.Fatalf("expected no HTTP request on invalid YAML, got %d total requests", reqCount)
	}

	// 4. JSON with unknown field fails before sending any HTTP request (no fallback bypass) and names the field.
	jsonBad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(jsonBad, []byte(`{"batch_id":"b-test","jobs":[{"name":"step-1","command":["echo"],"bogus_field":"x"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errBuf.Reset()
	if code := Run([]string{"submit", "-a", srv.URL, jsonBad}, &out, &errBuf); code == 0 {
		t.Fatalf("expected error for unknown JSON field, got exit 0")
	}
	if !strings.Contains(errBuf.String(), "bogus_field") {
		t.Fatalf("expected error to mention unknown field 'bogus_field', got: %s", errBuf.String())
	}
	if reqCount != 2 {
		t.Fatalf("expected no HTTP request on invalid JSON, got %d total requests", reqCount)
	}
}

func TestResolveBuildVersion(t *testing.T) {
	if got := resolveBuildVersion("v0.13.0", &debug.BuildInfo{}); got != "v0.13.0" {
		t.Fatalf("explicit version overwritten: %q", got)
	}
	if got := resolveBuildVersion("dev", &debug.BuildInfo{Main: debug.Module{Version: "v0.13.0"}}); got != "v0.13.0" {
		t.Fatalf("module version = %q", got)
	}
	vcs := &debug.BuildInfo{
		Main: debug.Module{Version: "(devel)"},
		Settings: []debug.BuildSetting{
			{Key: "vcs.revision", Value: "bc5866d81c7a30fc959c56306e9a60cbeacf7628"},
			{Key: "vcs.modified", Value: "false"},
		},
	}
	if got := resolveBuildVersion("dev", vcs); got != "dev-bc5866d" {
		t.Fatalf("clean vcs version = %q", got)
	}
	vcs.Settings[1].Value = "true"
	if got := resolveBuildVersion("dev", vcs); got != "dev-bc5866d-dirty" {
		t.Fatalf("dirty vcs version = %q", got)
	}
	if got := resolveBuildVersion("dev", &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}); got != "dev" {
		t.Fatalf("fallback version = %q", got)
	}
}
