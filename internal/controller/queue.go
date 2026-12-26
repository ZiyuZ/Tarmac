package controller

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func (c *Controller) handlePauseBatch(paused bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		batch, err := c.setBatchPaused(r.Context(), id, paused)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, batch)
	}
}

func (c *Controller) setBatchPaused(ctx context.Context, id string, paused bool) (*model.Batch, error) {
	lock := c.batchDispatchLock(id)
	lock.Lock()
	defer lock.Unlock()
	c.queueMu.Lock()
	defer c.queueMu.Unlock()
	batch, err := c.store.SetBatchPaused(ctx, id, paused)
	if err == nil {
		c.queueRevision++
		c.events.Publish("batch_updated", batch)
	}
	return batch, err
}

func (c *Controller) handleReorderBatch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action string `json:"action"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	id := r.PathValue("id")
	if _, err := c.store.GetBatch(r.Context(), id); err != nil {
		writeErr(w, err)
		return
	}
	result, err := c.reorder(r.Context(), store.QueueMove{BatchID: id, Action: req.Action})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"batch_id": id, "job_ids": result.JobIDs, "queue_position": result.Position,
	})
}

func (c *Controller) handleReorderJob(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action   string `json:"action"`
		Position *int   `json:"position"`
		Scope    string `json:"scope"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Scope != "" && req.Scope != "batch" {
		writeJSONError(w, http.StatusBadRequest, "scope must be batch or omitted")
		return
	}
	move := store.QueueMove{JobID: r.PathValue("id"), WithinBatch: req.Scope == "batch", Action: strings.ToLower(strings.TrimSpace(req.Action))}
	if (move.Action == "position") != (req.Position != nil) || (req.Position != nil && *req.Position < 0) {
		writeJSONError(w, http.StatusBadRequest, "provide a non-negative position only for the position action")
		return
	}
	if req.Position != nil {
		move.Position = *req.Position
	}
	job, err := c.store.GetJob(r.Context(), move.JobID)
	if err != nil {
		writeErr(w, err)
		return
	}
	if job.Status != model.JobStatusQueued {
		writeJSONError(w, http.StatusConflict, "only queued jobs can be reordered")
		return
	}
	if job.ExecutionID != "" {
		if move.WithinBatch {
			writeJSONError(w, http.StatusConflict, "job already dispatched to a worker")
			return
		}
		client, ok := c.transport.Client(job.AssignedNode)
		if !ok {
			writeJSONError(w, http.StatusBadGateway, "worker client is not connected")
			return
		}
		resp, err := client.ReorderQueue(r.Context(), job.ExecutionID, model.WorkerReorderRequest{Action: move.Action, Position: move.Position})
		if err != nil {
			writeJSONError(w, http.StatusBadGateway, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"job_id": job.ID, "execution_id": resp.ExecutionID, "queue_position": resp.QueuePosition,
		})
		return
	}
	result, err := c.reorder(r.Context(), move)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"job_id": job.ID, "priority": result.Priority, "queue_position": result.Position,
	})
}

func (c *Controller) reorder(ctx context.Context, move store.QueueMove) (*store.QueueResult, error) {
	c.queueMu.Lock()
	defer c.queueMu.Unlock()
	result, err := c.store.ReorderQueue(ctx, move)
	if err == nil && len(result.Changes) > 0 {
		c.queueRevision++
		c.events.Publish("queue_reordered", result.Changes)
	}
	return result, err
}
