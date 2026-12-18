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
	"github.com/ZiyuZ/Tarmac/internal/results"
)

// A short job may finish entirely between controller ticks.
func TestBundledPythonReports(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 unavailable")
	}
	env := setupTestController(t)
	registerAndStartLocalNode(t, env)
	if code, data := doJSONReq(t, "PUT", env.baseURL+"/api/settings", map[string]int{"report_significant_digits": 8}); code != 200 {
		t.Fatalf("change report precision: %d %s", code, data)
	}
	projectDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(projectDir, ".tarmac.toml"), []byte("project = 'vision'"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, project := range []string{"", "vision", "another"} {
		path := filepath.Join(t.TempDir(), "input data")
		if err := os.WriteFile(path, []byte("owner="+project), 0600); err != nil {
			t.Fatal(err)
		}
		ref := model.ExternalResource{Project: project, Name: "sample", Path: path}
		if err := env.store.SaveExternalResource(t.Context(), "local", ref); err != nil {
			t.Fatal(err)
		}
	}
	purgeFile(t, filepath.Join(env.workerDir, "resources/shared/corpus"), "shared data")
	script := `from tarmac import job, resources, runtime
import json, os
assert os.environ["TARMAC_REPORT_DIGITS"] == "8"
assert runtime.enabled and runtime.node_id == "local" and runtime.project == "vision" and runtime.gpus == 0
assert runtime.tmp_dir is not None and runtime.tmp_dir.is_dir()
(runtime.tmp_dir / "scratch.bin").write_text("temp", encoding="utf-8")
assert resources.project_dir.is_dir() and resources.shared_dir.is_dir()
assert resources.project_dir != resources.shared_dir
assert set(json.loads(os.environ["TARMAC_RESOURCES"])) == {"sample", "corpus"}
assert resources.names() == ("corpus", "sample")
assert "sample" in resources and resources.get("missing") is None
assert resources.path("sample").read_text() == "owner=vision"
assert resources["corpus"].read_text() == "shared data"
assert job.enabled and job.batch_id == "sdk" and job.job_id and job.job_name == "example"
assert job.attempt == 1 and job.execution_id
job.output("checkpoints/state.txt").write_text(str(runtime.tmp_dir), encoding="utf-8")
assert job.message("started" + "x" * 70000)
assert job.progress("Epoch 2/4", 3, 10)
for _ in job.track(range(2), stage="验证"):
    pass
assert job.progress("Epoch 2/4", 6, 10)
assert job.progress("验证", 1, 2)
assert job.metrics({"loss": 0.25}, step=1, phase="val")
assert job.message("evaluating")
assert job.result({"test/acc": 0.9123456789}, conclusion="Ready")
assert job.config({"build": ["test", 42]})
job.artifact("results/score.txt").write_text("0.9", encoding="utf-8")
`
	code, data := doJSONReq(t, "POST", env.baseURL+"/api/jobs", map[string]any{
		"batch_id": "sdk", "name": "example", "work_dir": projectDir, "inject_python": true, "command": []string{py, "-c", script}, "max_retries": 0,
		"env": map[string]string{"TARMAC_RESOURCES": "override", "PYTHONPATH": t.TempDir(), "HTTP_PROXY": "http://127.0.0.1:1", "NO_PROXY": ""},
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
		if j.Status != model.JobStatusSucceeded || j.Progress == nil || j.Progress.Stage != "验证" || j.Progress.StageIndex != 4 || j.Progress.Percent == nil || *j.Progress.Percent != 50 {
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
		ckptPath := filepath.Join(j.OutputDir, "checkpoints", "state.txt")
		tmpDirBytes, err := os.ReadFile(ckptPath)
		if err != nil || len(tmpDirBytes) == 0 {
			t.Fatalf("expected job.output file at %s: %v", ckptPath, err)
		}
		if _, err := os.Stat(string(tmpDirBytes)); !os.IsNotExist(err) {
			t.Fatalf("expected tmp_dir %q to be cleaned after job exit, err=%v", string(tmpDirBytes), err)
		}
		code, data = doJSONReq(t, "GET", env.baseURL+"/api/results/"+j.ID, nil)
		var result results.Row
		if code != 200 || json.Unmarshal(data, &result) != nil || result.Conclusion != "Ready" || string(result.Config) != `{"build":["test",42]}` || result.PhaseMetrics["val"]["loss"].Value != 0.25 || result.PhaseMetrics["summary"]["test/acc"].Value != 0.91234568 || len(result.Artifacts) != 1 {
			t.Fatalf("result: %s", data)
		}
		for _, tc := range []struct {
			query               string
			count, summaryIndex int
		}{{"", 2, 1}, {"?include_messages=1", 5, 3}} {
			query, n := tc.query, tc.count
			code, data = doJSONReq(t, "GET", url+"/metrics"+query, nil)
			var rows []model.JobMetric
			if code != 200 || json.Unmarshal(data, &rows) != nil || len(rows) != n || rows[tc.summaryIndex].Phase != "summary" || rows[tc.summaryIndex].Metrics["test/acc"] != 0.91234568 {
				t.Fatalf("metrics %s: %s", query, data)
			}
			if n == 5 && (len(rows[0].Message) != 70007 || rows[2].Message != "evaluating") {
				t.Fatalf("message history: %s", data)
			}
		}
		// Downstream dependent job on the same node should receive upstream output via TARMAC_DEPS / job.dep_output.
		evalScript := `from tarmac import job
assert job.dep_names() == ("example",)
state = (job.dep_output("example") / "checkpoints/state.txt").read_text(encoding="utf-8")
assert state
job.result({"upstream_ok": 1}, conclusion="Verified dep_output")
`
		code, data = doJSONReq(t, "POST", env.baseURL+"/api/jobs", map[string]any{
			"batch_id": "sdk", "name": "eval", "work_dir": projectDir, "node": "local",
			"depends_on": []string{j.ID}, "inject_python": true, "command": []string{py, "-c", evalScript}, "max_retries": 0,
		})
		var evalJob model.Job
		if code != http.StatusCreated || json.Unmarshal(data, &evalJob) != nil {
			t.Fatalf("submit eval: %d %s", code, data)
		}
		for evalDeadline := time.Now().Add(6 * time.Second); time.Now().Before(evalDeadline); time.Sleep(30 * time.Millisecond) {
			ej, err := env.store.GetJob(t.Context(), evalJob.ID)
			if err != nil {
				t.Fatal(err)
			}
			if !ej.Status.IsTerminal() {
				continue
			}
			if ej.Status != model.JobStatusSucceeded {
				_, logs := doJSONReq(t, "GET", env.baseURL+"/api/jobs/"+evalJob.ID+"/logs", nil)
				t.Fatalf("eval job failed: %+v logs: %s", ej, logs)
			}
			return
		}
		t.Fatal("eval job did not finish")
	}
	t.Fatal("job did not finish")
}
