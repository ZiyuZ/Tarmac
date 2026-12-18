package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestBatchPriorityCLIWorkflow(t *testing.T) {
	serverURL := startCLIEnv(t)
	runCLI(t, "node", "pause", "-a", serverURL, "local")

	// 1. tarmac run --priority -10 initializes a low-priority batch.
	out := runCLI(t, "run", "-a", serverURL, "--batch", "bg-sweep", "--name", "j1", "--priority", "-10", "--work-dir", "", "--", "echo", "1")
	var j1 jobReceipt
	if err := json.Unmarshal([]byte(out), &j1); err != nil {
		t.Fatal(err)
	}
	// Appending without --priority inherits -10.
	out = runCLI(t, "run", "-a", serverURL, "--batch", "bg-sweep", "--name", "j2", "--work-dir", "", "--", "echo", "2")
	var j2 jobReceipt
	if err := json.Unmarshal([]byte(out), &j2); err != nil {
		t.Fatal(err)
	}
	// Appending with explicit --priority 0 overrides just that job.
	out = runCLI(t, "run", "-a", serverURL, "--batch", "bg-sweep", "--name", "j3", "--priority", "0", "--work-dir", "", "--", "echo", "3")
	var j3 jobReceipt
	if err := json.Unmarshal([]byte(out), &j3); err != nil {
		t.Fatal(err)
	}

	// Verify exported YAML has top-level priority: -10 and only overrides j3 with priority: 0.
	exported := runCLI(t, "export", "-a", serverURL, "bg-sweep")
	doc, err := parseBatchSubmitDoc([]byte(exported))
	if err != nil {
		t.Fatalf("parse exported yaml: %v\n%s", err, exported)
	}
	if doc.Priority == nil || *doc.Priority != -10 {
		t.Fatalf("exported batch priority = %v, want -10\n%s", doc.Priority, exported)
	}
	byName := map[string]*int{}
	for _, j := range doc.Jobs {
		byName[j.Name] = j.Priority
	}
	if byName["j1"] != nil || byName["j2"] != nil {
		t.Fatalf("inherited jobs should omit per-job priority in export: %v", byName)
	}
	if byName["j3"] == nil || *byName["j3"] != 0 {
		t.Fatalf("overridden job j3 should keep explicit priority 0: %v", byName)
	}

	// 2. tarmac submit --priority -15 overrides top-level batch priority.
	spec := filepath.Join(t.TempDir(), "batch.yaml")
	if err := os.WriteFile(spec, []byte("batch_id: file-low\njobs:\n  - name: a\n    work_dir: ''\n    command: ['echo', 'a']\n  - name: b\n    work_dir: ''\n    priority: 0\n    command: ['echo', 'b']\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runCLI(t, "submit", "-a", serverURL, "--priority", "-15", spec)
	statusText := runCLI(t, "status", "-a", serverURL, "-t")
	if !strings.Contains(statusText, "file-low (priority -15)") {
		t.Fatalf("status -t should show batch priority:\n%s", statusText)
	}

	// 3. tarmac edit --batch --priority -20 updates batch and all queued jobs.
	editOut := runCLI(t, "edit", "-a", serverURL, "--batch", "--priority", "-20", "-t", "bg-sweep")
	if !strings.Contains(editOut, "priority=-20") {
		t.Fatalf("edit --batch -t output: %s", editOut)
	}
	var showResp struct {
		Batch model.Batch  `json:"batch"`
		Jobs  []*model.Job `json:"jobs"`
	}
	rawShow := runCLI(t, "show", "-a", serverURL, "--batch", "--full", "bg-sweep")
	if err := json.Unmarshal([]byte(rawShow), &showResp); err != nil {
		t.Fatal(err)
	}
	if showResp.Batch.Priority != -20 {
		t.Fatalf("batch priority = %d, want -20", showResp.Batch.Priority)
	}
	for _, j := range showResp.Jobs {
		if j.Priority != -20 {
			t.Fatalf("job %s priority = %d, want -20", j.Name, j.Priority)
		}
	}

	// 4. tarmac edit --priority -3 <job_id> updates only that job without bumping config_revision.
	var stdout, stderr bytes.Buffer
	if code := Run([]string{"edit", "-a", serverURL, "--priority", "-3", j1.ID}, &stdout, &stderr); code != 0 {
		t.Fatalf("edit job priority failed (%d): %s", code, stderr.String())
	}
	var jobShow struct {
		Job model.Job `json:"job"`
	}
	if err := json.Unmarshal([]byte(runCLI(t, "show", "-a", serverURL, "--full", j1.ID)), &jobShow); err != nil {
		t.Fatal(err)
	}
	if jobShow.Job.Priority != -3 || jobShow.Job.ConfigRevision != 1 {
		t.Fatalf("job after priority edit: priority=%d rev=%d", jobShow.Job.Priority, jobShow.Job.ConfigRevision)
	}
}
