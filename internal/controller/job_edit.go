package controller

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"path/filepath"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func decodeEdit(r *http.Request, edit any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(edit)
}

func (c *Controller) handleEditBatch(w http.ResponseWriter, r *http.Request) {
	var edit store.BatchEdit
	if err := decodeEdit(r, &edit); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if edit.NotifyOn != nil && !isValidNotifyOn(string(*edit.NotifyOn)) {
		writeJSONError(w, http.StatusBadRequest, "invalid notify_on")
		return
	}
	if edit.OnFailure != nil && !isValidOnFailure(string(*edit.OnFailure)) {
		writeJSONError(w, http.StatusBadRequest, "invalid on_failure")
		return
	}
	if edit.NotifyDebounceSec != nil && (*edit.NotifyDebounceSec < 0 || *edit.NotifyDebounceSec > 600) {
		writeJSONError(w, http.StatusBadRequest, "notify_debounce_sec must be between 0 and 600")
		return
	}
	if edit.ProjectDir != nil && *edit.ProjectDir != "" && !filepath.IsAbs(*edit.ProjectDir) {
		writeJSONError(w, http.StatusBadRequest, "project_dir must be an absolute path on the controller")
		return
	}
	var (
		batch           *model.Batch
		priorityChanges map[string]int
		err             error
	)
	if edit.Priority != nil {
		c.queueMu.Lock()
		batch, priorityChanges, err = c.store.EditBatch(r.Context(), r.PathValue("id"), edit)
		if err == nil {
			if len(priorityChanges) > 0 {
				c.queueRevision++
				c.events.Publish("queue_reordered", priorityChanges)
			}
			c.events.Publish("batch_updated", batch)
		}
		c.queueMu.Unlock()
	} else {
		batch, _, err = c.store.EditBatch(r.Context(), r.PathValue("id"), edit)
		if err == nil {
			c.events.Publish("batch_updated", batch)
		}
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, batch)
}

func (c *Controller) handleEditJob(w http.ResponseWriter, r *http.Request) {
	var edit store.JobEdit
	if err := decodeEdit(r, &edit); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	job, err := c.editJob(r.Context(), r.PathValue("id"), edit)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (c *Controller) editJob(ctx context.Context, id string, edit store.JobEdit) (*model.Job, error) {
	lock := c.dispatchLock(id)
	lock.Lock()
	defer lock.Unlock()
	c.queueMu.Lock()
	defer c.queueMu.Unlock()
	before, err := c.store.GetJob(ctx, id)
	if err != nil {
		return nil, err
	}
	job, err := c.store.EditJob(ctx, id, edit)
	if err != nil {
		return nil, err
	}
	configChanged := job.ConfigRevision != before.ConfigRevision
	priorityChanged := job.Priority != before.Priority
	if configChanged || priorityChanged {
		c.queueRevision++
		c.mu.Lock()
		if _, ok := c.queueReasons[id]; ok {
			c.queueReasons = maps.Clone(c.queueReasons)
			delete(c.queueReasons, id)
		}
		c.mu.Unlock()
	}
	c.attachQueueReasons(job)
	if priorityChanged {
		c.events.Publish("queue_reordered", map[string]int{id: job.Priority})
	}
	if configChanged || priorityChanged {
		c.publishJob(job)
	}
	return job, nil
}

func (c *Controller) handleJobRevisions(w http.ResponseWriter, r *http.Request) {
	history, err := c.store.ListJobRevisions(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, history)
}
