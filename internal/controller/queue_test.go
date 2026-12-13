package controller

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func TestReorderInterleavedBatches(t *testing.T) {
	env := setupTestController(t)
	ctx := t.Context()
	for _, id := range []string{"a", "b", "empty"} {
		if err := env.store.CreateBatch(ctx, &model.Batch{ID: id}); err != nil {
			t.Fatal(err)
		}
	}
	for i, id := range []string{"a1", "b1", "a2", "b2", "a3", "busy", "bound"} {
		job := &model.Job{ID: id, Name: id, BatchID: id[:1], Command: []string{"true"}, CreatedAt: int64(i + 1)}
		if id == "busy" || id == "bound" {
			job.ExecutionID, job.AssignedNode, job.Priority = "exec-"+id, "remote", 99
			if id == "busy" {
				job.Status = model.JobStatusRunning
			}
		}
		if err := env.store.CreateJob(ctx, job); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want ...string) {
		t.Helper()
		jobs, err := env.store.ListJobs(ctx, store.JobFilter{})
		if err != nil {
			t.Fatal(err)
		}
		var order []string
		for _, job := range jobs {
			if job.ID == "busy" || job.ID == "bound" {
				if job.Priority != 99 || job.ExecutionID != "exec-"+job.ID {
					t.Fatalf("modified dispatched job: %+v", job)
				}
				continue
			}
			order = append(order, job.ID)
		}
		if !slices.Equal(order, want) {
			t.Fatalf("order %v, want %v", order, want)
		}
	}
	post := func(target string, payload map[string]any, want int) []byte {
		t.Helper()
		code, data := doJSONReq(t, "POST", env.baseURL+"/api/"+target+"/reorder", payload)
		if code != want {
			t.Fatalf("%s: got %d %s, want %d", target, code, data, want)
		}
		return data
	}
	first, err := env.store.GetJob(ctx, "a1")
	if err != nil {
		t.Fatal(err)
	}
	check("a1", "b1", "a2", "b2", "a3")
	front := map[string]any{"action": "front"}
	within := map[string]any{"action": "front", "scope": "batch"}
	post("jobs/b2", within, 200)
	check("a1", "b2", "a2", "b1", "a3")
	data := post("batches/b", front, 200)
	var resp struct {
		IDs []string `json:"job_ids"`
		Pos int      `json:"queue_position"`
	}
	if err := json.Unmarshal(data, &resp); err != nil || !slices.Equal(resp.IDs, []string{"b2", "b1"}) || resp.Pos != 0 {
		t.Fatalf("batch result: %s", data)
	}
	check("b2", "b1", "a1", "a2", "a3")
	if _, err := env.ctrl.claimJob(ctx, first, &placement{}); !errors.Is(err, errQueueChanged) {
		t.Fatalf("stale dispatch plan: %v", err)
	}
	post("jobs/a3", map[string]any{"action": "position", "position": 1, "scope": "batch"}, 200)
	check("b2", "b1", "a1", "a3", "a2")
	post("batches/b", map[string]any{"action": "back"}, 200)
	check("a1", "a3", "a2", "b2", "b1")
	post("jobs/b1", front, 200)
	check("b1", "a1", "a3", "a2", "b2")
	post("jobs/bound", within, 409)
	post("jobs/busy", front, 409)
	post("batches/empty", front, 409)
	post("batches/unknown", front, 404)
	post("batches/a", map[string]any{"action": "down"}, 400)
	post("jobs/a2", map[string]any{"action": "position"}, 400)
	post("jobs/a2", map[string]any{"action": "front", "scope": "invalid"}, 400)
	check("b1", "a1", "a3", "a2", "b2")
}
