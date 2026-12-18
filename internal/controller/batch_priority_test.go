package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func TestBatchPriorityInheritanceAndBulkEdit(t *testing.T) {
	env := setupTestController(t)
	ctx := context.Background()

	// 1. Submit a low-priority batch via /api/batches/submit.
	//    step-1 inherits -10; step-2 explicitly overrides to 0.
	code, raw := doJSONReq(t, http.MethodPost, env.baseURL+"/api/batches/submit", map[string]any{
		"batch_id": "low-batch",
		"priority": -10,
		"jobs": []map[string]any{
			{"name": "step-1", "command": []string{"echo", "1"}, "work_dir": "", "gpus": 0},
			{"name": "step-2", "command": []string{"echo", "2"}, "work_dir": "", "gpus": 0, "priority": 0},
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("submit low-batch: %d %s", code, raw)
	}
	var subResp struct {
		BatchID string       `json:"batch_id"`
		Jobs    []*model.Job `json:"jobs"`
	}
	if err := json.Unmarshal(raw, &subResp); err != nil {
		t.Fatal(err)
	}
	if subResp.Jobs[0].Priority != -10 || subResp.Jobs[1].Priority != 0 {
		t.Fatalf("unexpected submitted priorities: %d, %d", subResp.Jobs[0].Priority, subResp.Jobs[1].Priority)
	}
	b, err := env.store.GetBatch(ctx, "low-batch")
	if err != nil || b.Priority != -10 {
		t.Fatalf("low-batch stored priority: %+v %v", b, err)
	}

	// 2. Append a job without priority -> inherits batch priority (-10).
	code, raw = doJSONReq(t, http.MethodPost, env.baseURL+"/api/jobs", map[string]any{
		"batch_id": "low-batch",
		"name":     "step-3",
		"command":  []string{"echo", "3"},
		"work_dir": "",
		"gpus":     0,
	})
	if code != http.StatusCreated {
		t.Fatalf("append step-3: %d %s", code, raw)
	}
	var step3 model.Job
	if err := json.Unmarshal(raw, &step3); err != nil {
		t.Fatal(err)
	}
	if step3.Priority != -10 {
		t.Fatalf("appended job should inherit -10, got %d", step3.Priority)
	}

	// 3. Submit a normal batch AFTER low-batch. Normal (0) must rank ahead of -10 jobs.
	code, raw = doJSONReq(t, http.MethodPost, env.baseURL+"/api/jobs", map[string]any{
		"batch_id": "normal-batch",
		"name":     "main",
		"command":  []string{"echo", "normal"},
		"work_dir": "",
		"gpus":     0,
	})
	if code != http.StatusCreated {
		t.Fatalf("submit normal-batch: %d %s", code, raw)
	}
	var normalJob model.Job
	if err := json.Unmarshal(raw, &normalJob); err != nil {
		t.Fatal(err)
	}
	if normalJob.Priority != 0 {
		t.Fatalf("normal job priority = %d, want 0", normalJob.Priority)
	}

	queued, err := env.store.ListJobs(ctx, store.JobFilter{Status: model.JobStatusQueued})
	if err != nil {
		t.Fatal(err)
	}
	posOf := func(id string) int {
		for i, j := range queued {
			if j.ID == id {
				return i
			}
		}
		return -1
	}
	if posOf(normalJob.ID) > posOf(subResp.Jobs[0].ID) || posOf(normalJob.ID) > posOf(step3.ID) {
		t.Fatalf("normal batch job should rank before low-batch inherited jobs: normal=%d step1=%d step3=%d",
			posOf(normalJob.ID), posOf(subResp.Jobs[0].ID), posOf(step3.ID))
	}

	// 4. Bulk-edit low-batch priority to -20 and verify all queued jobs in low-batch update (including step-2) and SSE publishes queue_reordered.
	sub, unsub := env.ctrl.events.Subscribe()
	defer unsub()

	code, raw = doJSONReq(t, http.MethodPatch, env.baseURL+"/api/batches/low-batch", map[string]any{
		"priority": -20,
		"expected": map[string]any{"priority": -10},
	})
	if code != http.StatusOK {
		t.Fatalf("patch low-batch priority: %d %s", code, raw)
	}
	var updatedBatch model.Batch
	if err := json.Unmarshal(raw, &updatedBatch); err != nil {
		t.Fatal(err)
	}
	if updatedBatch.Priority != -20 {
		t.Fatalf("updated batch priority = %d, want -20", updatedBatch.Priority)
	}
	lowJobs, err := env.store.ListJobs(ctx, store.JobFilter{BatchID: "low-batch"})
	if err != nil {
		t.Fatal(err)
	}
	for _, j := range lowJobs {
		if j.Priority != -20 {
			t.Fatalf("job %s priority = %d, want -20", j.Name, j.Priority)
		}
	}

	// Confirm queue_reordered SSE event arrived with all 3 low-batch jobs.
	sawReorder := false
	deadline := time.After(2 * time.Second)
	for !sawReorder {
		select {
		case evt := <-sub:
			if evt.Type == "queue_reordered" {
				var changes map[string]int
				if err := json.Unmarshal(evt.Data, &changes); err != nil || len(changes) != 3 {
					t.Fatalf("unexpected queue_reordered payload: %s %v", evt.Data, err)
				}
				sawReorder = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for queue_reordered event")
		}
	}

	// 5. Stale expected priority must fail with 409 Conflict.
	code, _ = doJSONReq(t, http.MethodPatch, env.baseURL+"/api/batches/low-batch", map[string]any{
		"priority": 5,
		"expected": map[string]any{"priority": -10},
	})
	if code != http.StatusConflict {
		t.Fatalf("stale expected priority: got %d, want 409", code)
	}

	// 6. Creating a new batch via POST /api/jobs with priority -5 sets batch priority to -5.
	code, raw = doJSONReq(t, http.MethodPost, env.baseURL+"/api/jobs", map[string]any{
		"batch_id": "single-low",
		"name":     "first",
		"command":  []string{"echo", "single"},
		"work_dir": "",
		"gpus":     0,
		"priority": -5,
	})
	if code != http.StatusCreated {
		t.Fatalf("create single-low: %d %s", code, raw)
	}
	singleBatch, err := env.store.GetBatch(ctx, "single-low")
	if err != nil || singleBatch.Priority != -5 {
		t.Fatalf("single-low batch priority = %+v %v", singleBatch, err)
	}
}
