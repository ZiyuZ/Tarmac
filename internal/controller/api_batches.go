package controller

import (
	"encoding/json"
	"net/http"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

// --- Batches handlers ---

func (c *Controller) handleListBatches(w http.ResponseWriter, r *http.Request) {
	var archived *bool
	if raw := r.URL.Query().Get("archived"); raw != "" {
		v := raw == "1" || raw == "true"
		archived = &v
	}
	batches, err := c.store.ListBatches(r.Context(), archived)
	if err != nil {
		writeErr(w, err)
		return
	}
	if batches == nil {
		batches = []*model.Batch{}
	}
	writeJSON(w, http.StatusOK, batches)
}

func (c *Controller) handleGetBatch(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	batch, err := c.store.GetBatch(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	if r.URL.Query().Get("compact") == "1" {
		writeJSON(w, http.StatusOK, map[string]any{"batch": batch})
		return
	}
	jobs, err := c.store.ListJobs(r.Context(), store.JobFilter{BatchID: id})
	if err != nil {
		writeErr(w, err)
		return
	}
	if jobs == nil {
		jobs = []*model.Job{}
	}
	c.attachQueueReasons(jobs...)
	writeJSON(w, http.StatusOK, map[string]any{
		"batch": batch,
		"jobs":  jobs,
	})
}

func (c *Controller) handleArchiveCompletedBatches(w http.ResponseWriter, r *http.Request) {
	var req struct {
		All      bool     `json:"all"`
		BatchIDs []string `json:"batch_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.All == (req.BatchIDs != nil) {
		writeJSONError(w, http.StatusBadRequest, "provide either all=true or batch_ids")
		return
	}
	ids, err := c.archiveCompletedBatches(r.Context(), req.BatchIDs, nil)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"archived": ids, "count": len(ids)})
}

func (c *Controller) handleArchiveBatch(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := c.store.ArchiveCompletedBatches(r.Context(), []string{id}, nil); err != nil {
		writeErr(w, err)
		return
	}
	batch, err := c.store.GetBatch(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	if !batch.Archived {
		writeJSONError(w, http.StatusConflict, "only non-empty batches with all jobs finished can be archived")
		return
	}
	c.events.Publish("batch_updated", batch)
	writeJSON(w, http.StatusOK, batch)
}

func (c *Controller) handleUnarchiveBatch(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	batch, err := c.store.RestoreBatch(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	c.events.Publish("batch_updated", batch)
	writeJSON(w, http.StatusOK, batch)
}
