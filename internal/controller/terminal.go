package controller

import (
	"context"
	"slices"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func (c *Controller) handleJobTerminal(ctx context.Context, job *model.Job) {
	if job.Status == model.JobStatusFailed || job.Status == model.JobStatusCancelled || job.Status == model.JobStatusBlocked {
		if job.Status == model.JobStatusCancelled && !job.SilentCancel {
			// The final worker poll may have started before the cancel request.
			if current, err := c.store.GetJob(ctx, job.ID); err == nil && current.Attempt == job.Attempt {
				job.SilentCancel = current.SilentCancel
			}
		}
		if dependents, err := c.store.ListJobDependents(ctx, job.ID); err == nil {
			for _, id := range dependents {
				c.blockDependent(ctx, job.ID, id)
			}
		}
	}

	// A guard pause preserves queued work even for stop_batch batches.
	if job.Status == model.JobStatusFailed && !(job.FailureKind == model.FailureVRAMGuard && job.BatchPaused) {
		if batch, err := c.store.GetBatch(ctx, job.BatchID); err == nil && batch.OnFailure == model.OnFailureStopBatch {
			c.stopBatchQueuedJobs(ctx, batch.ID)
		}
	}

	c.notify.OnJobTerminal(ctx, job)
	c.archiveEphemeral(ctx, []string{job.BatchID})
}

// Both a scheduler tick and a terminal callback can observe the same failure.
// Only the caller that transitions the queued job propagates it and notifies.
func (c *Controller) blockDependent(ctx context.Context, upstreamID, id string) {
	if job := c.markDependentBlocked(ctx, upstreamID, id); job != nil {
		c.handleJobTerminal(ctx, job)
	}
}

// Recheck both sides under the queue lock in case of a retry or stale snapshot.
func (c *Controller) markDependentBlocked(ctx context.Context, upstreamID, id string) *model.Job {
	c.queueMu.Lock()
	defer c.queueMu.Unlock()
	job, err := c.store.GetJob(ctx, id)
	if err != nil || !job.AwaitingDispatch() || !slices.Contains(job.DependsOn, upstreamID) {
		return nil
	}
	upstream, err := c.store.GetJob(ctx, upstreamID)
	if err != nil || !upstream.Status.IsTerminal() || upstream.Status == model.JobStatusSucceeded {
		return nil
	}
	job.SilentCancel = upstream.CancelAcknowledged() && upstream.BatchID == job.BatchID
	job.Status = model.JobStatusBlocked
	job.FailureKind = model.FailureDependency
	job.FailureReason = "upstream job failed/cancelled"
	job.FinishedAt = model.NowUnix()
	if err := c.store.UpdateJob(ctx, job); err != nil {
		return nil
	}
	c.publishJob(job)
	return job
}

func (c *Controller) stopBatchQueuedJobs(ctx context.Context, batchID string) {
	c.queueMu.Lock()
	defer c.queueMu.Unlock()
	jobs, err := c.store.ListJobs(ctx, store.JobFilter{BatchID: batchID, Status: model.JobStatusQueued})
	if err != nil {
		return
	}
	now := model.NowUnix()
	for _, j := range jobs {
		// Worker-queued executions already own reservations. Only the
		// worker can confirm their cancellation during a concurrent handoff.
		if !j.AwaitingDispatch() {
			continue
		}
		j.Status = model.JobStatusCancelled
		j.FailureKind = ""
		j.FailureReason = "batch stopped on failure"
		j.FinishedAt = now
		if err := c.store.UpdateJob(ctx, j); err != nil {
			continue
		}
		c.publishJob(j)
	}
}
