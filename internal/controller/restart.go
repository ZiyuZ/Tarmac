package controller

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

const restartHoldSeconds int64 = 30

type pendingRestart struct {
	execID        string
	preferredNode string
	reservedGPUs  []string
	targetDir     string
	requestedAt   int64
}

func (c *Controller) publishJob(job *model.Job) {
	if job == nil {
		return
	}
	snapshot := *job
	c.mu.RLock()
	_, snapshot.Restarting = c.restarts[job.ID]
	c.mu.RUnlock()
	c.events.Publish("job_updated", &snapshot)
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
	pr.execID = ""
	pr.requestedAt = model.NowUnix()
	return true
}

func (c *Controller) readyRestart(jobID string) *pendingRestart {
	c.mu.RLock()
	defer c.mu.RUnlock()
	pr := c.restarts[jobID]
	if pr == nil || pr.execID != "" {
		return nil
	}
	cp := *pr
	cp.reservedGPUs = slices.Clone(pr.reservedGPUs)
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
	id := r.PathValue("id")
	job, code, err := c.restartSingleJob(r.Context(), id)
	if err != nil {
		if code != 0 {
			writeJSONError(w, code, err.Error())
		} else {
			writeErr(w, err)
		}
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{
		"id":     job.ID,
		"job_id": job.ID,
		"status": "restarting",
	})
}

func (c *Controller) restartSingleJob(ctx context.Context, id string) (*model.Job, int, error) {
	lock := c.dispatchLock(id)
	lock.Lock()
	defer lock.Unlock()

	job, err := c.store.GetJob(ctx, id)
	if err != nil {
		return nil, 0, err
	}
	if job.Status.IsTerminal() {
		return nil, http.StatusConflict, fmt.Errorf("cannot restart finished job in status %q; use retry instead", job.Status)
	}
	if job.AwaitingDispatch() {
		if c.readyRestart(job.ID) != nil {
			return job, http.StatusAccepted, nil
		}
		return nil, http.StatusConflict, errors.New("job is queued and has not started yet")
	}
	if job.ExecutionID == "" {
		return nil, http.StatusConflict, fmt.Errorf("job in status %q has no active execution to restart", job.Status)
	}
	if c.isRestartingExec(job.ID, job.ExecutionID) {
		return job, http.StatusAccepted, nil
	}

	targetDir := ""
	if job.SyncSummary != nil {
		targetDir = job.SyncSummary.TargetDir
	}
	pr := &pendingRestart{
		execID:        job.ExecutionID,
		preferredNode: job.AssignedNode,
		reservedGPUs:  slices.Clone(job.AssignedGPUs),
		targetDir:     targetDir,
		requestedAt:   model.NowUnix(),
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
	settings := c.getSettings()
	if err := client.Cancel(ctx, job.ExecutionID, settings.CancelGraceSeconds); err != nil {
		c.clearRestart(job.ID)
		return nil, http.StatusBadGateway, err
	}
	c.publishJob(job)
	return job, http.StatusAccepted, nil
}
