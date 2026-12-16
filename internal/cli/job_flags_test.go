package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestRunEnvironmentOutput(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Name string            `json:"name"`
			Env  map[string]string `json:"env"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Env["TOKEN"] != "secret" {
			t.Error("expected job environment")
		}
		if req.Name == "conflict" {
			http.Error(w, `{"error":"duplicate name","env":{"TOKEN":"secret"}}`, http.StatusConflict)
			return
		}
		_, _ = w.Write([]byte(`{"id":"j","env":{"TOKEN":"secret"}}`))
	}))
	defer srv.Close()
	args := []string{"-a", srv.URL, "run", "--env", "TOKEN=secret"}
	if out := runCLI(t, append(args, "-t", "--", "true")...); !strings.Contains(out, "Submitted job j") || strings.Contains(out, "secret") {
		t.Fatalf("unexpected summary: %q", out)
	}
	if got := runCLI(t, append(args, "--", "true")...); strings.Contains(got, "secret") || !strings.Contains(got, `"id":"j"`) {
		t.Fatalf("unexpected receipt %s", got)
	}
	var out, stderr bytes.Buffer
	if Run(append(args, "-n", "conflict", "--", "true"), &out, &stderr) == 0 || out.Len() > 0 || !strings.Contains(stderr.String(), "duplicate name") || strings.Contains(stderr.String(), "secret") {
		t.Fatalf("unexpected failure output: %q %q", out.String(), stderr.String())
	}
}

func TestRunDirectoryDefaults(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	calls := make(chan map[string]any, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/jobs" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		var p map[string]any
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			t.Error(err)
		}
		calls <- p
		_, _ = w.Write([]byte("{}"))
	}))
	defer srv.Close()

	runCLI(t, "-a", srv.URL, "run", "-b", "batch", "--", "true")
	p := <-calls
	if _, set := p["work_dir"]; set || p["project_dir"] != cwd {
		t.Fatalf("cwd incorrectly treated as an override: %v", p)
	}
	runCLI(t, "-a", srv.URL, "run", "-b", "batch", "-w", "project", "--", "true")
	p = <-calls
	if p["work_dir"] != filepath.Join(cwd, "project") || p["project_dir"] != p["work_dir"] {
		t.Fatalf("wrong explicit project: %v", p)
	}
	runCLI(t, "-a", srv.URL, "run", "-b", "batch", "-w", "", "--", "true")
	p = <-calls
	if p["work_dir"] != "" || p["project_dir"] != "" {
		t.Fatalf("explicit empty project cannot inherit: %v", p)
	}
}

func readSubmittedJob(t *testing.T, addr, id string) model.Job {
	t.Helper()
	var got model.Job
	if _, _, err := newAPIClient(addr).doJSON(t.Context(), http.MethodGet, "/api/jobs/"+id, nil, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestJobOptionsRoundTrip(t *testing.T) {
	addr := startCLIEnv(t)
	project := t.TempDir()
	runCLI(t, "-a", addr, "run", "--node", "absent", "-b", "workspace", "-n", "first", "-w", project,
		"--clean", "--inject-python", "--collect", "*.json", "--env", "KEY=a", "--env", "KEY=b=c", "--", "true")
	raw := runCLI(t, "-a", addr, "run", "--node", "absent", "-b", "workspace", "-n", "second", "--", "true")
	var second model.Job
	if err := json.Unmarshal([]byte(raw), &second); err != nil || readSubmittedJob(t, addr, second.ID).WorkDir != project {
		t.Fatalf("expected append to inherit %q: %s %v", project, raw, err)
	}
	runCLI(t, "-a", addr, "edit", "--after", "first", "-w", "", second.ID)
	for _, format := range []string{"yaml", "json"} {
		exported := runCLI(t, "-a", addr, "export", "-f", format, "workspace")
		path := filepath.Join(t.TempDir(), "batch."+format)
		if err := os.WriteFile(path, []byte(strings.Replace(exported, "workspace", "copy-"+format, 1)), 0600); err != nil {
			t.Fatal(err)
		}
		var replay struct{ Jobs []model.Job }
		raw := runCLI(t, "-a", addr, "submit", path)
		if err := json.Unmarshal([]byte(raw), &replay); err != nil || len(replay.Jobs) != 2 || strings.Contains(raw, `"env"`) || strings.Contains(raw, `"command"`) {
			t.Fatalf("%s round trip: %s %v", format, raw, err)
		}
		jobs := make(map[string]model.Job)
		for _, j := range replay.Jobs {
			jobs[j.Name] = readSubmittedJob(t, addr, j.ID)
		}
		first, second := jobs["first"], jobs["second"]
		if first.WorkDir != project || !first.CleanWorkspace || !first.InjectPython || first.Env["KEY"] != "b=c" || first.CollectGlob != "*.json" {
			t.Fatalf("lost project options in %s: %+v", format, first)
		}
		if second.WorkDir != "" || !slices.Equal(second.DependsOn, []string{first.ID}) {
			t.Fatalf("lost explicit empty directory or dependencies in %s: %+v", format, second)
		}
	}
}

func TestClearJobOptions(t *testing.T) {
	addr := startCLIEnv(t)
	runCLI(t, "-a", addr, "run", "--node", "absent", "-b", "clear", "-n", "first", "-w", t.TempDir(), "--", "true")
	raw := runCLI(t, "-a", addr, "run", "--node", "absent", "-b", "clear", "--work-dir", "",
		"--after", "first", "--require", "local", "--env", "A=1", "--", "true")
	var job model.Job
	if err := json.Unmarshal([]byte(raw), &job); err != nil {
		t.Fatal(err)
	}
	if summary := runCLI(t, "-a", addr, "show", job.ID); strings.Contains(summary, `"env"`) || strings.Contains(summary, `"command"`) || !strings.Contains(summary, `"work_dir":""`) {
		t.Fatalf("unexpected job summary %s", summary)
	}
	if full := runCLI(t, "-a", addr, "show", "--full", job.ID); !strings.Contains(full, `"env":{"A":"1"}`) || !strings.Contains(full, `"metrics_count":0`) {
		t.Fatalf("unexpected full config %s", full)
	}
	job = readSubmittedJob(t, addr, job.ID)
	if job.WorkDir != "" || len(job.DependsOn) != 1 || len(job.RequireTags) != 1 || job.Env["A"] != "1" {
		t.Fatalf("expected explicit empty work_dir and initial options: %s", raw)
	}
	runCLI(t, "-a", addr, "edit", "--after=", "--require=", "--unset-env", "A", job.ID)
	var got model.Job
	if _, _, err := newAPIClient(addr).doJSON(t.Context(), http.MethodGet, "/api/jobs/"+job.ID, nil, &got); err != nil {
		t.Fatal(err)
	}
	if got.ID != job.ID || got.WorkDir != "" || len(got.DependsOn) != 0 || len(got.RequireTags) != 0 || len(got.Env) != 0 || got.ConfigRevision != job.ConfigRevision+1 {
		t.Fatalf("clear did not persist: %+v", got)
	}
}

func TestSubmitRelativeDirectories(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	addr := startCLIEnv(t)
	stored := t.TempDir()
	runCLI(t, "-a", addr, "run", "-b", "dirs", "-w", stored, "--node", "absent", "--", "true")
	file := filepath.Join(t.TempDir(), "jobs.yaml")
	submit := func(doc string) []model.Job {
		t.Helper()
		if err := os.WriteFile(file, []byte("batch_id: dirs\n"+doc), 0600); err != nil {
			t.Fatal(err)
		}
		var resp struct{ Jobs []model.Job }
		if err := json.Unmarshal([]byte(runCLI(t, "-a", addr, "submit", file)), &resp); err != nil {
			t.Fatal(err)
		}
		for i, j := range resp.Jobs {
			resp.Jobs[i] = readSubmittedJob(t, addr, j.ID)
		}
		return resp.Jobs
	}
	jobs := submit(`project_dir: root
jobs:
  - {node: absent, command: [echo]}
  - {node: absent, command: [echo], work_dir: ./other}
  - {node: absent, command: [echo], work_dir: ""}
`)
	if len(jobs) != 3 || jobs[0].WorkDir != filepath.Join(cwd, "root") || jobs[1].WorkDir != filepath.Join(cwd, "other") || jobs[2].WorkDir != "" {
		t.Fatalf("bad directory values: %+v", jobs)
	}
	jobs = submit("jobs: [{node: absent, command: [echo]}]")
	if len(jobs) != 1 || jobs[0].WorkDir != stored {
		t.Fatalf("append lost stored default: %+v", jobs)
	}
}
