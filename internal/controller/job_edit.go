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
		return errors.New("null is not allowed in job edits")
	}
	return errors.ErrUnsupported
})

func (c *Controller) handleEditJob(w http.ResponseWriter, r *http.Request) {
	var edit store.JobEdit
	if err := json.UnmarshalRead(r.Body, &edit, json.RejectUnknownMembers(true), json.WithUnmarshalers(rejectEditNull)); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid job edit: expected editable fields with non-null values")
		return
	}
	job, err := c.editQueuedJob(r.Context(), r.PathValue("id"), edit)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (c *Controller) editQueuedJob(ctx context.Context, id string, edit store.JobEdit) (*model.Job, error) {
	// Same order as claimJob. Placements computed against the previous
	// configuration must not reach the worker after a successful edit.
	lock := c.dispatchLock(id)
	lock.Lock()
	defer lock.Unlock()
	c.queueMu.Lock()
	defer c.queueMu.Unlock()
	job, err := c.store.EditQueuedJob(ctx, id, edit)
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
