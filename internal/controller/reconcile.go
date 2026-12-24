package controller

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/ZiyuZ/Tarmac/internal/gpu"
	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/notify"
	"github.com/ZiyuZ/Tarmac/internal/transport"
)

func (c *Controller) reconcileNodes(ctx context.Context) {
	nodes, err := c.store.ListNodes(ctx)
	if err != nil {
		return
	}

	for _, node := range nodes {
		if !node.Enabled {
			continue
		}
		nc := c.connection(node.ID)
		if !nc.TryLock() {
			continue
		}
		client, ok := c.transport.Client(node.ID)
		if !ok && node.AutoConnect {
			c.restoreNode(ctx, node.ID, nc)
			continue
		}
		if !ok {
			nc.Unlock()
			continue
		}
		nc.Unlock()
		status, err := client.Status(ctx)
		// Stop or edit can race an in-flight poll. Ignore stale replies.
		if !nc.TryLock() {
			continue
		}
		if current, ok := c.transport.Client(node.ID); !ok || current != client {
			nc.Unlock()
			continue
		}
		if err != nil {
			if ctx.Err() != nil {
				nc.Unlock()
				return
			}
			if node.AutoConnect {
				// A surviving client does not imply its worker survived. Drop only
				// the transport and reconnect through the normal health handshake.
				c.transport.StopNode(node.ID, false)
				nc.retryLater()
				c.clearNodeStatus(node.ID)
			}
			node.Status = model.NodeStatusOffline
			node.LastError = err.Error()
			_ = c.store.UpdateNodeTelemetry(ctx, node)
			c.publishNode(node)
			nc.Unlock()
			continue
		}

		// An empty poll after all acknowledgements is the safe point to
		// reconnect and replace a compatible worker with the new build.
		if c.transport.Draining(node.ID) && len(status.Running)+len(status.Queued)+len(status.Completed) == 0 {
			c.transport.StopNode(node.ID, false)
			c.clearNodeStatus(node.ID)
			c.restoreNode(ctx, node.ID, nc)
			continue
		}
		nc.reset()
		now := model.NowUnix()
		node.Status = model.NodeStatusOnline
		node.LastError = ""
		node.LastSeenAt = now
		node.GPUProbeError = gpuProbeProblem(status)
		offset := workerOffset(now - status.WorkerTime)
		node.GPUSnapshot = status.GPUs
		node.CPUPercent = status.CPUPercent
		node.MemUsedMB = status.MemUsedMB
		node.MemTotalMB = status.MemTotalMB
		node.DiskFreeGB = status.DiskFreeGB
		node.DiskTotalGB = status.DiskTotalGB
		node.OSInfo = status.OSInfo
		node.Hostname = status.Hostname
		_ = c.store.UpdateNodeTelemetry(ctx, node)

		stateKey := fmt.Sprintf("%s|%d|%d|%s", node.Status, len(status.Running), len(status.Completed), node.GPUProbeError)

		c.mu.Lock()
		reconnected := c.nodeStatuses[node.ID] == nil
		c.nodeStatuses[node.ID] = status
		sampleInterval := int64(c.settings.UsageSampleIntervalSec)
		if sampleInterval <= 0 {
			sampleInterval = 30
		}
		lastSample := c.lastUsageAt[node.ID]
		shouldSample := lastSample == 0 || now-lastSample >= sampleInterval
		if shouldSample {
			c.lastUsageAt[node.ID] = now
		}

		prevState := c.lastNodeState[node.ID]
		lastEv := c.lastNodeEventAt[node.ID]
		shouldPublish := prevState != stateKey || now-lastEv >= 5
		if shouldPublish {
			c.lastNodeState[node.ID] = stateKey
			c.lastNodeEventAt[node.ID] = now
		}
		c.mu.Unlock()

		if shouldSample {
			var utilSum float64
			var vramUsed, vramTotal int
			for _, g := range status.GPUs {
				utilSum += float64(g.Utilization)
				vramUsed += g.MemoryUsedMB
				vramTotal += g.MemoryTotalMB
			}
			var utilAvg float64
			if len(status.GPUs) > 0 {
				utilAvg = utilSum / float64(len(status.GPUs))
			}
			_ = c.store.AppendNodeUsage(ctx, &model.NodeUsage{
				NodeID:      node.ID,
				CPUPercent:  status.CPUPercent,
				MemUsedMB:   status.MemUsedMB,
				MemTotalMB:  status.MemTotalMB,
				GPUUtilAvg:  utilAvg,
				VRAMUsedMB:  vramUsed,
				VRAMTotalMB: vramTotal,
				CreatedAt:   now,
			})
		}

		if shouldPublish {
			c.publishNode(node)
		}
		nc.Unlock()

		activeExecs := make(map[string]struct{}, len(status.Running)+len(status.Queued)+len(status.Completed))
		for _, exec := range status.Running {
			activeExecs[exec.ExecutionID] = struct{}{}
			c.reconcileRunningExec(ctx, client, exec, offset)
		}
		for _, exec := range status.Queued {
			activeExecs[exec.ExecutionID] = struct{}{}
		}
		completionCtx := ctx
		if reconnected {
			completionCtx = notify.FromReconnectedWorker(ctx)
		}
		for _, exec := range status.Completed {
			activeExecs[exec.ExecutionID] = struct{}{}
			c.reconcileCompletedExec(completionCtx, client, exec, offset)
		}
		c.reconcileOrphanedJobs(completionCtx, node.ID, activeExecs)
	}
}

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
		save := c.store.UpdateJob
		if restarting {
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
	if err != nil || job.ExecutionID != exec.ExecutionID {
		return
	}
	if job.Status == model.JobStatusQueued || job.Status == model.JobStatusSyncing {
		job.Status = model.JobStatusRunning
		if exec.StartedAt > 0 {
			job.StartedAt = offset.at(exec.StartedAt)
		}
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

	if exec.Cancelled {
		job.Status = model.JobStatusCancelled
	} else if exec.ExitCode != nil && *exec.ExitCode == 0 {
		job.Status = model.JobStatusSucceeded
		job.FailureReason = ""
	} else {
		job.Status = model.JobStatusFailed
		job.FailureReason = "execution failed"
		if exec.OOMSuspect {
			job.FailureReason = "exit 137 (suspected OOM/SIGKILL)"
		} else if exec.WriteRestricted {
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
	if job.Status == model.JobStatusFailed && job.Attempt-job.RetryBase <= job.MaxRetries {
		return c.store.RequeueFailedJob(ctx, job)
	}
	return c.store.UpdateJob(ctx, job)
}

func (c *Controller) publishNode(node *model.Node) {
	snapshot := *node
	snapshot.GPUSnapshot = append([]model.GPUInfo(nil), node.GPUSnapshot...)
	c.decorateNode(&snapshot)
	c.events.Publish("node_updated", &snapshot)
}

// Probe metadata is transient, like the live worker status.
func (c *Controller) decorateNode(node *model.Node) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	node.ExecutionActivity = nil
	node.GPUSampledAt = 0
	st := c.nodeStatuses[node.ID]
	if node.Status == model.NodeStatusOnline {
		node.GPUProbeError = gpuProbeProblem(st)
	}
	if st != nil && node.Status == model.NodeStatusOnline {
		offset := workerOffset(node.LastSeenAt - st.WorkerTime)
		node.GPUSampledAt = offset.at(st.GPUSampledAt)
		for _, exec := range st.Running {
			if exec.Activity != nil {
				if node.ExecutionActivity == nil {
					node.ExecutionActivity = make(map[string]model.ExecutionActivity)
				}
				node.ExecutionActivity[exec.ExecutionID] = offset.activity(*exec.Activity)
			}
		}
	}
	applyGPUThreshold(node, c.settings)
}

// Persist raw telemetry. Derive eligibility when rendering or scheduling so
// settings changes take effect without waiting for another GPU sample.
func applyGPUThreshold(node *model.Node, settings model.Settings) {
	for i := range node.GPUSnapshot {
		gpu.ApplyVRAMLimit(&node.GPUSnapshot[i], settings.ExternalGPUBusyPercent)
	}
}
