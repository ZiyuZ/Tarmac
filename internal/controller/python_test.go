package controller

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// A short job may finish entirely between controller ticks.
func TestBundledPythonReports(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 unavailable")
	}
	env := setupTestController(t)
	registerAndStartLocalNode(t, env)
	script := `import tarmac_job as job
assert job.enabled and job.batch_id == "sdk" and job.job_id and job.job_name == "example"
assert job.message("started" + "x" * 70000)
assert job.progress(step=1, total=2)
assert job.metrics(step=1, loss=0.25)
assert job.message("evaluating")
assert job.summary({"test/acc": 0.9})
job.artifact("results/score.txt").write_text("0.9")
`
	code, data := doJSONReq(t, "POST", env.baseURL+"/api/jobs", map[string]any{
		"batch_id": "sdk", "name": "example", "command": []string{py, "-c", script}, "max_retries": 0,
		"env": map[string]string{"PYTHONPATH": t.TempDir(), "HTTP_PROXY": "http://127.0.0.1:1", "NO_PROXY": ""},
	})
	var submitted model.Job
	if code != http.StatusCreated || json.Unmarshal(data, &submitted) != nil {
		t.Fatalf("submit: %d %s", code, data)
	}
	url := env.baseURL + "/api/jobs/" + submitted.ID
	for deadline := time.Now().Add(6 * time.Second); time.Now().Before(deadline); time.Sleep(30 * time.Millisecond) {
		j, err := env.store.GetJob(t.Context(), submitted.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !j.Status.IsTerminal() {
			continue
		}
		if j.Status != model.JobStatusSucceeded || j.Progress == nil || j.Progress.Message != "evaluating" || j.Progress.Percent == nil || *j.Progress.Percent != 50 || len(j.Artifacts) == 0 {
			_, logs := doJSONReq(t, "GET", url+"/logs", nil)
			t.Fatalf("job: %+v logs: %s", j, logs)
		}
		if len(j.Artifacts) != 1 || j.Artifacts[0].Path != "results/score.txt" {
			t.Fatalf("unexpected artifacts: %+v", j.Artifacts)
		}
		local := filepath.Join(env.ctrlDir, "artifacts", j.BatchID, j.ID, "results", "score.txt")
		if contents, err := os.ReadFile(local); err != nil || string(contents) != "0.9" {
			t.Fatalf("collected file: %q, %v", contents, err)
		}
		for query, n := range map[string]int{"": 2, "?include_messages=1": 4} {
			code, data = doJSONReq(t, "GET", url+"/metrics"+query, nil)
			var rows []model.JobMetric
			if code != 200 || json.Unmarshal(data, &rows) != nil || len(rows) != n || rows[n-1].Phase != "summary" || rows[n-1].Metrics["test/acc"] != 0.9 {
				t.Fatalf("metrics %s: %s", query, data)
			}
			if n == 4 && (len(rows[0].Message) != 70007 || rows[2].Message != "evaluating") {
				t.Fatalf("message history: %s", data)
			}
		}
		return
	}
	t.Fatal("job did not finish")
}
