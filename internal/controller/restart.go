package controller

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

type pendingRestart struct {
	execID      string
	yield       bool // true = stop and return to queue; false = immediate restart
	requestedAt int64
}

func (c *Controller) applyPendingTransitionLocked(job *model.Job) {
	pr := c.restarts[job.ID]
	if pr == nil {
		job.Restarting = false
		job.Requeuing = false
		return
	}
	job.Restarting = !pr.yield
	job.Requeuing = pr.yield && pr.execID != ""
}

func (c *Controller) setRestart(jobID string, pr *pendingRestart) {
	c.mu.Lock()
	c.restarts[jobID] = pr
	c.mu.Unlock()
}

func (c *Controller) clearRestart(jobID string) bool {
	c.mu.Lock()
	_, existed := c.restarts[jobID]
	delete(c.restarts, jobID)
	c.mu.Unlock()
	return existed
}

func (c *Controller) isRestartingExec(jobID, execID string) bool {
	if execID == "" {
		return false
	}
	c.mu.RLock()
	pr := c.restarts[jobID]
	ok := pr != nil && pr.execID == execID
	c.mu.RUnlock()
	return ok
}

func (c *Controller) markRestartReady(jobID, execID string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	pr := c.restarts[jobID]
	if pr == nil || pr.execID != execID {
		return false
	}
	if pr.yield {
		delete(c.restarts, jobID)
		return true
	}
	pr.execID = ""
	pr.requestedAt = model.NowUnix()
	return true
}

func (c *Controller) readyTransition(jobID string) *pendingRestart {
	c.mu.RLock()
	defer c.mu.RUnlock()
	pr := c.restarts[jobID]
	if pr == nil || pr.execID != "" {
		return nil
	}
	cp := *pr
	return &cp
}

func (c *Controller) pruneRestarts(jobs map[string]*model.Job) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id := range c.restarts {
		j, ok := jobs[id]
		if !ok || j.Status.IsTerminal() {
			delete(c.restarts, id)
		}
	}
}

func (c *Controller) handleRestartJob(w http.ResponseWriter, r *http.Request) {
	c.handleActiveTransition(w, r, false)
}

func (c *Controller) handleRequeueJob(w http.ResponseWriter, r *http.Request) {
	c.handleActiveTransition(w, r, true)
}

func (c *Controller) handleActiveTransition(w http.ResponseWriter, r *http.Request, yield bool) {
	job, code, err := c.transitionActiveJob(r.Context(), r.PathValue("id"), yield)
	if err != nil {
		if code != 0 {
			writeJSONError(w, code, err.Error())
		} else {
			writeErr(w, err)
		}
		return
	}
	status := "restarting"
	if yield {
		status = "requeuing"
	}
	writeJSON(w, http.StatusAccepted, map[string]string{
		"id":     job.ID,
		"job_id": job.ID,
		"status": status,
	})
}

func (c *Controller) transitionActiveJob(ctx context.Context, id string, yield bool) (*model.Job, int, error) {
	lock := c.dispatchLock(id)
	lock.Lock()
	defer lock.Unlock()

	verb := "restart"
	if yield {
		verb = "requeue"
	}

	job, err := c.store.GetJob(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	if job.Status.IsTerminal() {
		return nil, http.StatusConflict, fmt.Errorf("cannot %s finished job in status %q; use retry instead", verb, job.Status)
	}
	if job.AwaitingDispatch() {
		if !yield {
			if pr := c.readyTransition(job.ID); pr != nil && !pr.yield {
				return job, http.StatusAccepted, nil
			}
			return nil, http.StatusConflict, errors.New("job is queued and has not started yet")
		}
		return nil, http.StatusConflict, errors.New("job is already queued")
	}
	if job.ExecutionID == "" {
		return nil, http.StatusConflict, fmt.Errorf("job in status %q has no active execution to %s", job.Status, verb)
	}

	c.mu.Lock()
	if existing := c.restarts[job.ID]; existing != nil && existing.execID == job.ExecutionID {
		changed := existing.yield != yield
		existing.yield = yield
		c.mu.Unlock()
		if changed {
			c.publishJob(job)
		}
		return job, http.StatusAccepted, nil
	}
	c.mu.Unlock()

	pr := &pendingRestart{
		execID:      job.ExecutionID,
		yield:       yield,
		requestedAt: model.NowUnix(),
	}
	if job.Status == model.JobStatusSyncing || job.Status == model.JobStatusCollecting {
		c.setRestart(job.ID, pr)
		c.publishJob(job)
		return job, http.StatusAccepted, nil
	}

	client, ok := c.transport.Client(job.AssignedNode)
	if !ok {
		return nil, http.StatusServiceUnavailable, errors.New("worker unavailable")
	}
	c.setRestart(job.ID, pr)
	if err := client.Cancel(ctx, job.ExecutionID, c.getSettings().CancelGraceSeconds); err != nil {
		c.clearRestart(job.ID)
		return nil, http.StatusBadGateway, err
	}
	c.publishJob(job)
	return job, http.StatusAccepted, nil
}
