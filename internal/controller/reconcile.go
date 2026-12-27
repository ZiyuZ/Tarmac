package controller

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/transport"
)

// Only a successful status response can tell us an execution has disappeared.
func (c *Controller) reconcileOrphanedJobs(ctx context.Context, nodeID string, activeExecs map[string]struct{}) {
	assigned, err := c.store.ListAssignedExecutions(ctx, nodeID)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("check executions on %s: %v", nodeID, err)
		}
		return
	}
	for _, ex := range assigned {
		if _, ok := activeExecs[ex.ExecutionID]; ok {
			continue
		}
		lock := c.dispatchLock(ex.JobID)
		lock.Lock()
		job, err := c.store.GetJob(ctx, ex.JobID)
		if err != nil || job.AssignedNode != nodeID || job.ExecutionID != ex.ExecutionID || job.Status.IsTerminal() {
			lock.Unlock()
			continue
		}
		st := job.Status
		restarting := c.isRestartingExec(job.ID, ex.ExecutionID)
		c.mu.Lock()
		delete(c.metricCursors, job.ExecutionID)
		c.mu.Unlock()
		job.Status = model.JobStatusFailed
		if job.FailureKind != model.FailureVRAMGuard {
			job.FailureKind = model.FailureWorkerLost
		}
		save := c.store.UpdateJob
		if job.FailureKind == model.FailureVRAMGuard {
			// Keep the confirmed stop even if the worker disappears during collection.
			restarting = false
			c.clearRestart(job.ID)
		} else if restarting {
			job.FailureReason = "worker lost execution during restart"
			if job.FinishedAt == 0 {
				job.FinishedAt = model.NowUnix()
			}
			save = c.store.RequeueRestartedJob
		} else if st == model.JobStatusCollecting {
			// Preserve the recorded exit code and time. Missing results alone
			// must never trigger a second training run.
			job.FailureReason = "worker lost execution before final metrics were collected. Command not retried."
		} else {
			job.FailureReason = "worker lost execution (restarted or crashed)"
			job.FinishedAt = model.NowUnix()
			if st == model.JobStatusQueued || st == model.JobStatusSyncing {
				// Keep the lost reservation in history without charging a run.
				job.RetryBase++
				save = c.store.RequeueFailedJob
			} else {
				save = c.saveExecutionOutcome
			}
		}
		saveErr := save(ctx, job)
		if saveErr == nil && restarting {
			c.markRestartReady(job.ID, ex.ExecutionID)
		}
		lock.Unlock()
		if saveErr != nil {
			continue
		}
		c.publishJob(job)
		if !restarting && job.Status == model.JobStatusFailed {
			c.handleJobTerminal(ctx, job)
		}
	}
}

func (c *Controller) reconcileRunningExec(ctx context.Context, client transport.WorkerClient, exec model.WorkerExecSummary, offset workerOffset) {
	job, err := c.store.GetJob(ctx, exec.JobID)
	if err != nil || job.ExecutionID != exec.ExecutionID || job.Status.IsTerminal() {
		return
	}
	if job.Status == model.JobStatusQueued || job.Status == model.JobStatusSyncing {
		if exec.StartedAt == 0 {
			return // The worker has reserved a slot but has not started the process.
		}
		job.Status = model.JobStatusRunning
		job.StartedAt = offset.at(exec.StartedAt)
		if err := c.store.UpdateJob(ctx, job); err != nil {
			log.Printf("persist running execution %s during reconciliation: %v", exec.ExecutionID, err)
			return
		}
		c.publishJob(job)
	}

	_ = c.mergeReports(ctx, client, job, offset)
}

func (c *Controller) reconcileCompletedExec(ctx context.Context, client transport.WorkerClient, exec model.WorkerExecSummary, offset workerOffset) {
	job, err := c.store.GetJob(ctx, exec.JobID)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			_ = client.Ack(ctx, exec.ExecutionID)
		}
		return
	}
	if job.ExecutionID != exec.ExecutionID || job.Status.IsTerminal() {
		// A previous attempt, or an ACK lost after the terminal update.
		_ = client.Ack(ctx, exec.ExecutionID)
		return
	}

	// The process has exited, even if collecting its results takes several polls.
	job.ExitCode = exec.ExitCode
	job.StartedAt = offset.at(exec.StartedAt)
	job.FinishedAt = offset.at(exec.FinishedAt)
	if job.Status != model.JobStatusCollecting {
		job.Status = model.JobStatusCollecting
		job.FailureReason = ""
		if trip := exec.VRAMTrip; trip != nil {
			// Gate the next handoff before collecting logs or artifacts. The
			// collecting transition also prevents re-pausing after manual resume.
			if trip.PauseBatch {
				if _, err := c.setBatchPaused(ctx, job.BatchID, true); err != nil {
					log.Printf("pause batch %s on VRAM guard: %v", job.BatchID, err)
					return
				}
			}
			job.FailureKind = model.FailureVRAMGuard
			job.FailureReason = trip.Reason()
		}
		if err := c.store.UpdateJob(ctx, job); err != nil {
			return
		}
		c.publishJob(job)
	}

	// The worker retains unacknowledged executions. Retry on the next poll
	// after a failed fetch or write, without retrying the command itself.
	if err := c.mergeReports(ctx, client, job, offset); err != nil {
		return
	}

	job.Artifacts = c.collectArtifacts(ctx, client, job, exec.ExecutionID)
	if err := c.collectFinalLog(ctx, client, job, exec.ExecutionID); err != nil {
		// Logs remain best effort. A failed archive must not hold up ACK or retries.
		log.Printf("archive log for execution %s: %v", exec.ExecutionID, err)
	}

	if job.FailureKind == model.FailureVRAMGuard {
		// Keep the pause policy even if collection spanned multiple polls
		// and the user has already resumed the batch.
		if exec.VRAMTrip != nil && exec.VRAMTrip.PauseBatch {
			job.BatchPaused = true
		}
		job.Status = model.JobStatusFailed
	} else if exec.Cancelled {
		job.Status = model.JobStatusCancelled
	} else if exec.ExitCode != nil && *exec.ExitCode == 0 {
		job.Status = model.JobStatusSucceeded
		job.FailureReason = ""
	} else {
		job.Status = model.JobStatusFailed
		job.FailureKind = model.FailureExit
		job.FailureReason = "execution failed"
		if exec.OOMSuspect {
			job.FailureKind = model.FailureOOM
			job.FailureReason = "exit 137 (suspected OOM/SIGKILL)"
		} else if exec.WriteRestricted {
			job.FailureKind = model.FailureWriteRestriction
			if exec.ExitCode != nil {
				job.FailureReason = fmt.Sprintf("exit %d (%s)", *exec.ExitCode, model.WriteRestrictedReason)
			} else {
				job.FailureReason = model.WriteRestrictedReason
			}
		} else if exec.ExitCode != nil {
			job.FailureReason = fmt.Sprintf("exit %d", *exec.ExitCode)
		}
	}

	lock := c.dispatchLock(job.ID)
	lock.Lock()
	restarting := c.isRestartingExec(job.ID, exec.ExecutionID)
	if restarting && job.FailureKind == model.FailureVRAMGuard {
		c.clearRestart(job.ID)
		restarting = false
	}
	var saveErr error
	if restarting {
		saveErr = c.store.RequeueRestartedJob(ctx, job)
		if saveErr == nil {
			c.markRestartReady(job.ID, exec.ExecutionID)
		}
	} else {
		saveErr = c.saveExecutionOutcome(ctx, job)
	}
	lock.Unlock()
	if saveErr != nil {
		return
	}
	c.publishJob(job)

	_ = client.Ack(ctx, exec.ExecutionID)
	c.mu.Lock()
	delete(c.metricCursors, exec.ExecutionID)
	c.mu.Unlock()

	if !restarting && job.Status.IsTerminal() {
		c.handleJobTerminal(ctx, job)
	}
}

// Persist the attempt and its next state together. Only an exhausted failure
// becomes visible to dependencies, batch policies and notification delivery.
func (c *Controller) saveExecutionOutcome(ctx context.Context, job *model.Job) error {
	if job.Status == model.JobStatusFailed && job.FailureKind != model.FailureVRAMGuard && job.Attempt-job.RetryBase <= job.MaxRetries {
		return c.store.RequeueFailedJob(ctx, job)
	}
	return c.store.UpdateJob(ctx, job)
}
