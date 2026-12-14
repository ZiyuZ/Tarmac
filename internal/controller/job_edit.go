package controller

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/http"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

// An omitted field means unchanged. Never coerce null to zero, an empty
// argument or an empty environment value.
var rejectEditNull = json.UnmarshalFromFunc(func(d *jsontext.Decoder, _ any) error {
	if d.PeekKind() == 'n' {
		return errors.New("null is not allowed in edits")
	}
	return errors.ErrUnsupported
})

func decodeEdit(r *http.Request, edit any) error {
	return json.UnmarshalRead(r.Body, edit, json.RejectUnknownMembers(true), json.WithUnmarshalers(rejectEditNull))
}

func (c *Controller) handleEditBatch(w http.ResponseWriter, r *http.Request) {
	var edit struct {
		NotifierRef string              `json:"notifier_ref"`
		NotifyOn    *model.NotifyPolicy `json:"notify_on"`
	}
	if err := decodeEdit(r, &edit); err != nil || edit.NotifierRef == "" {
		writeJSONError(w, http.StatusBadRequest, "expected notifier_ref and optional notify_on")
		return
	}
	if edit.NotifyOn != nil && !isValidNotifyOn(string(*edit.NotifyOn)) {
		writeJSONError(w, http.StatusBadRequest, "invalid notify_on")
		return
	}
	batch, err := c.store.SetBatchNotifier(r.Context(), r.PathValue("id"), edit.NotifierRef, edit.NotifyOn)
	if err != nil {
		writeErr(w, err)
		return
	}
	c.events.Publish("batch_updated", batch)
	writeJSON(w, http.StatusOK, batch)
}

func (c *Controller) handleEditJob(w http.ResponseWriter, r *http.Request) {
	var edit store.JobEdit
	if err := decodeEdit(r, &edit); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid job edit: expected editable fields with non-null values")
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
	// Same order as claimJob. Placements computed against the previous
	// configuration must not reach the worker after a successful edit.
	lock := c.dispatchLock(id)
	lock.Lock()
	defer lock.Unlock()
	c.queueMu.Lock()
	defer c.queueMu.Unlock()
	job, err := c.store.EditJob(ctx, id, edit)
	if err != nil {
		return nil, err
	}
	changed := job.ConfigRevision != edit.ExpectedRevision
	if changed {
		c.queueRevision++
		c.mu.Lock()
		delete(c.queueReasons, id)
		c.mu.Unlock()
	}
	c.attachQueueReasons(job)
	if changed {
		c.events.Publish("job_updated", job)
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
