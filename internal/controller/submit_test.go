package controller

import (
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func TestRejectedSubmissionLeavesNoJobsOrEvents(t *testing.T) {
	env := setupTestController(t)
	events, unsubscribe := env.ctrl.events.Subscribe()
	defer unsubscribe()
	job := func(name string, deps ...string) map[string]any {
		return map[string]any{"name": name, "command": []string{"true"}, "depends_on": deps}
	}
	badGPU := job("training")
	badGPU["gpus"] = -1

	for _, tc := range []struct {
		batch  string
		jobs   []map[string]any
		status int
	}{
		{"invalid-later-job", []map[string]any{job("evaluation", "training"), badGPU}, 400},
		{"duplicate-name", []map[string]any{job("training"), job("training")}, 409},
		{"missing-dependency", []map[string]any{job("training"), job("evaluation", "training", "missing")}, 400},
		{"cycle", []map[string]any{job("A", "B"), job("B", "C"), job("C", "A")}, 400},
		{"single", []map[string]any{job("evaluation", "missing")}, 400},
	} {
		t.Run(tc.batch, func(t *testing.T) {
			path := "/api/batches/submit"
			payload := map[string]any{"jobs": tc.jobs}
			if len(tc.jobs) == 1 {
				path = "/api/jobs"
				payload = tc.jobs[0]
			}
			payload["batch_id"] = tc.batch
			status, body := doJSONReq(t, "POST", env.baseURL+path, payload)
			if status != tc.status {
				t.Fatalf("expected %d, got %d %s", tc.status, status, body)
			}
			if _, err := env.store.GetBatch(t.Context(), tc.batch); !errors.Is(err, model.ErrNotFound) {
				t.Fatalf("batch persisted: %v", err)
			}
			if jobs, err := env.store.ListJobs(t.Context(), store.JobFilter{BatchID: tc.batch}); err != nil || len(jobs) != 0 {
				t.Fatalf("jobs persisted: %+v %v", jobs, err)
			}
			select {
			case event := <-events:
				t.Fatalf("event was published for rejected submission: %s %s", event.Type, event.Data)
			default:
			}
		})
	}
}

func TestBatchForwardReferencesAndNodeConstraints(t *testing.T) {
	env := setupTestController(t)
	tags := []string{"data-a", "4090"}
	status, data := doJSONReq(t, "POST", env.baseURL+"/api/batches/submit", map[string]any{
		"batch_id": "pipeline", "project_dir": "project", "on_failure": "stop_batch",
		"jobs": []map[string]any{
			{"name": "evaluation", "command": []string{"true"}, "depends_on": []string{"training"}},
			{"name": "training", "command": []string{"true"}, "require_tags": tags, "gpus": 1, "max_retries": 0},
		},
	})
	var result struct {
		Jobs []model.Job `json:"jobs"`
	}
	if status != http.StatusCreated || json.Unmarshal(data, &result) != nil || len(result.Jobs) != 2 {
		t.Fatalf("submit: %d %s", status, data)
	}
	eval, train := result.Jobs[0], result.Jobs[1]
	if !slices.Equal(eval.DependsOn, []string{train.ID}) || !slices.Equal(train.RequireTags, tags) {
		t.Fatalf("incomplete response: %s", data)
	}
	projectDir, err := filepath.Abs("project")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := env.store.GetJob(t.Context(), train.ID); err != nil || !slices.Equal(got.RequireTags, tags) || got.MaxRetries != 0 || got.WorkDir != projectDir {
		t.Fatalf("lost job settings: %+v %v", got, err)
	}
	if deps, err := env.store.ListJobDeps(t.Context(), eval.ID); err != nil || !slices.Equal(deps, eval.DependsOn) {
		t.Fatalf("forward reference: %v %v", deps, err)
	}

	// Appending a job resolves existing names and IDs without overwriting batch policy.
	status, data = doJSONReq(t, "POST", env.baseURL+"/api/jobs", map[string]any{
		"batch_id": "pipeline", "on_failure": "continue", "name": "post", "command": []string{"true"},
		"depends_on": []string{"evaluation", eval.ID}, "require_tags": tags,
	})
	var post model.Job
	if status != http.StatusCreated || json.Unmarshal(data, &post) != nil || !slices.Equal(post.DependsOn, []string{eval.ID}) || !slices.Equal(post.RequireTags, tags) {
		t.Fatalf("append: %d %s", status, data)
	}
	if batch, err := env.store.GetBatch(t.Context(), "pipeline"); err != nil || batch.OnFailure != model.OnFailureStopBatch || batch.ProjectDir != projectDir || post.WorkDir != projectDir {
		t.Fatalf("existing batch changed: %+v %v", batch, err)
	}
	status, data = doJSONReq(t, "POST", env.baseURL+"/api/jobs", map[string]any{
		"batch_id": "reports", "command": []string{"true"}, "depends_on": []string{post.ID},
	})
	if status != http.StatusCreated {
		t.Fatalf("cross-batch ID reference: %d %s", status, data)
	}
}

func TestFailedAppendRollsBackOnDependencyWriteError(t *testing.T) {
	env := setupTestController(t)
	ctx := t.Context()
	if err := env.store.CreateBatch(ctx, &model.Batch{ID: "old"}); err != nil {
		t.Fatal(err)
	}
	if err := env.store.CreateJob(ctx, &model.Job{ID: "existing", Name: "existing", BatchID: "old", Command: []string{"true"}, Status: model.JobStatusSucceeded}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.store.DB().ExecContext(ctx, `
		CREATE TRIGGER reject_dependency BEFORE INSERT ON job_deps
		BEGIN SELECT RAISE(ABORT, 'dependency write failed'); END`); err != nil {
		t.Fatal(err)
	}
	status, body := doJSONReq(t, "POST", env.baseURL+"/api/batches/submit", map[string]any{
		"batch_id": "old", "jobs": []map[string]any{
			{"name": "train", "command": []string{"true"}},
			{"name": "eval", "command": []string{"true"}, "depends_on": []string{"train"}},
		},
	})
	if status != http.StatusInternalServerError {
		t.Fatalf("expected injected failure: %d %s", status, body)
	}
	jobs, err := env.store.ListJobs(ctx, store.JobFilter{BatchID: "old"})
	if err != nil || len(jobs) != 1 || jobs[0].ID != "existing" || jobs[0].Status != model.JobStatusSucceeded {
		t.Fatalf("failed append changed existing batch: %+v %v", jobs, err)
	}
}

func TestAppendWorkspacePrecedence(t *testing.T) {
	env := setupTestController(t)
	project, other := t.TempDir(), t.TempDir()
	if err := env.store.CreateBatch(t.Context(), &model.Batch{ID: "b", ProjectDir: project}); err != nil {
		t.Fatal(err)
	}
	for i, docDir := range []string{"", other} {
		payload := map[string]any{"batch_id": "b", "project_dir": docDir, "jobs": []map[string]any{
			{"command": []string{"train"}},
			{"command": []string{"test"}, "work_dir": project},
			{"command": []string{"report"}, "work_dir": ""},
		}}
		code, body := doJSONReq(t, "POST", env.baseURL+"/api/batches/submit", payload)
		var got struct{ Jobs []model.Job }
		if code != 201 || json.Unmarshal(body, &got) != nil || len(got.Jobs) != 3 ||
			got.Jobs[0].WorkDir != []string{project, other}[i] || got.Jobs[1].WorkDir != project || got.Jobs[2].WorkDir != "" {
			t.Fatalf("append: %d %s", code, body)
		}
	}
	b, err := env.store.GetBatch(t.Context(), "b")
	if err != nil || b.ProjectDir != project {
		t.Fatalf("mutated default: %+v %v", b, err)
	}
}
