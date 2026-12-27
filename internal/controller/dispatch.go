package controller

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"path/filepath"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/transport"
)

func (c *Controller) claimJob(ctx context.Context, candidate *model.Job, plan *placement) (*model.Job, error) {
	lock := c.dispatchLock(candidate.ID)
	lock.Lock()
	defer lock.Unlock()
	job, err := c.reserveJob(ctx, candidate, plan)
	if err != nil {
		return nil, err
	}
	if job.Status == model.JobStatusFailed {
		c.handleJobTerminal(ctx, job)
		return nil, errors.New(job.FailureReason)
	}
	return job, nil
}

func (c *Controller) reserveJob(ctx context.Context, candidate *model.Job, plan *placement) (*model.Job, error) {
	node := plan.node
	c.queueMu.Lock()
	defer c.queueMu.Unlock()
	if plan.queueRevision != c.queueRevision {
		return nil, errQueueChanged
	}
	plan.nodeRevision = c.connection(node.ID).revision
	job, err := c.store.GetJob(ctx, candidate.ID)
	if err != nil {
		return nil, err
	}
	if !job.AwaitingDispatch() || (!plan.restarting && job.BatchPaused) ||
		job.Attempt != candidate.Attempt || job.ConfigRevision != candidate.ConfigRevision {
		return nil, errors.New("job is no longer awaiting dispatch")
	}
	if err := c.archiveAttemptLog(job); err != nil {
		return nil, fmt.Errorf("archive previous execution log: %w", err)
	}
	job.Status = model.JobStatusSyncing
	job.FailureKind = ""
	job.FailureReason = ""
	job.AssignedNode = node.ID
	job.AssignedGPUs = plan.gpus
	job.SyncSummary = &model.SyncSummary{SourceDir: job.WorkDir, TargetDir: plan.targetDir}
	job.Attempt++
	job.ExecutionID = fmt.Sprintf("%s-%d-%d", job.ID, job.Attempt, time.Now().UnixNano())
	job.OutputDir = filepath.Join(node.DataDir, "jobs", job.BatchID, job.Name)
	job.StartedAt = model.NowUnix()
	if job.NeedsWorkspaceReset() && node.Kind == model.NodeKindLocal && job.WorkDir != "" {
		job.Status = model.JobStatusFailed
		job.FailureKind = model.FailureSync
		job.FailureReason = "clean_workspace cannot be used when local node shares the source work_dir"
		job.FinishedAt = model.NowUnix()
	}
	if err := c.store.UpdateJob(ctx, job); err != nil {
		return nil, err
	}
	c.clearRestart(job.ID)
	c.publishJob(job)
	return job, nil
}

func (c *Controller) resolveDepOutputs(ctx context.Context, job *model.Job, nodeID string) map[string]string {
	if len(job.DependsOn) == 0 {
		return nil
	}
	var sameNode []*model.Job
	nameCounts := make(map[string]int, len(job.DependsOn))
	for _, depID := range job.DependsOn {
		dep, err := c.store.GetJob(ctx, depID)
		if err != nil || dep.Status != model.JobStatusSucceeded || dep.AssignedNode != nodeID || dep.OutputDir == "" {
			continue
		}
		sameNode = append(sameNode, dep)
		nameCounts[dep.Name]++
	}
	if len(sameNode) == 0 {
		return nil
	}
	out := make(map[string]string, len(sameNode))
	for _, dep := range sameNode {
		key := dep.Name
		if key == "" || nameCounts[key] > 1 {
			key = dep.ID
		}
		out[key] = dep.OutputDir
	}
	return out
}

func (c *Controller) dispatchJob(ctx context.Context, candidate *model.Job, plan *placement) error {
	return c.startDispatch(ctx, candidate, plan, nil)
}

func (c *Controller) startDispatch(ctx context.Context, candidate *model.Job, plan *placement, loop *nodeLoop) error {
	node := plan.node
	client, ok := c.transport.Client(node.ID)
	if !ok || c.transport.Draining(node.ID) {
		return fmt.Errorf("worker unavailable for dispatch on node %s", node.ID)
	}
	job, err := c.claimJob(ctx, candidate, plan)
	if err != nil {
		return err
	}
	if loop != nil {
		loop.start(ctx, node.ID, false, func() {
			if err := c.finishDispatch(ctx, job, plan, client); err != nil && ctx.Err() == nil && !errors.Is(err, errQueueChanged) {
				log.Printf("dispatch %s on %s: %v", job.ID, node.ID, err)
			}
		})
		return nil
	}
	return c.finishDispatch(ctx, job, plan, client)
}

func (c *Controller) finishDispatch(ctx context.Context, job *model.Job, plan *placement, client transport.WorkerClient) error {
	node, gpus := plan.node, plan.gpus
	execID, outputDir := job.ExecutionID, job.OutputDir
	syncRes, err := c.syncer.SyncWithReset(ctx, client, node, job.WorkDir, plan.targetDir, job.NeedsWorkspaceReset())
	var status *model.WorkerStatusResponse
	if err == nil && job.GPUs > 0 {
		status, _ = client.Status(ctx, nil)
	}

	lock := c.dispatchLock(job.ID)
	lock.Lock()
	defer lock.Unlock()

	c.queueMu.Lock()
	current, readErr := c.store.GetJob(ctx, job.ID)
	changed := plan.nodeRevision != c.connection(node.ID).revision
	c.queueMu.Unlock()
	if readErr != nil {
		return readErr
	}
	if current.Status != model.JobStatusSyncing || current.ExecutionID != execID {
		return errors.New("job is no longer awaiting execution")
	}
	job = current

	// No process was admitted. Return the slot without spending a retry or
	// losing a pending restart when the worker is temporarily busy.
	release := func(reason error) error {
		job.ResetForQueue()
		job.Attempt--
		if err := c.store.UpdateJob(ctx, job); err != nil {
			return errors.Join(reason, err)
		}
		if !c.markRestartReady(job.ID, execID) && plan.restarting {
			c.setRestart(job.ID, &pendingRestart{requestedAt: model.NowUnix()})
		}
		c.publishJob(job)
		return reason
	}

	if err == nil {
		job.WorkspaceCleaned = job.CleanWorkspace
	}
	currentClient, connected := c.transport.Client(node.ID)
	if changed || !connected || currentClient != client || (!plan.restarting && job.BatchPaused) || c.isRestartingExec(job.ID, execID) {
		return release(errQueueChanged)
	}
	if err != nil {
		job.Status = model.JobStatusFailed
		job.FailureKind = model.FailureSync
		job.FailureReason = fmt.Sprintf("sync failed: %v", err)
		job.FinishedAt = model.NowUnix()
		if saveErr := c.saveExecutionOutcome(ctx, job); saveErr != nil {
			return errors.Join(err, saveErr)
		}
		c.publishJob(job)
		if job.Status.IsTerminal() {
			c.handleJobTerminal(ctx, job)
		}
		return err
	}
	if job.GPUs > 0 && !placementStillValid(job, gpus, status, c.getSettings()) {
		return release(errors.New("GPU placement changed during sync"))
	}

	job.GitCommit = syncRes.Git.Commit
	job.GitDirty = syncRes.Git.Dirty
	job.SyncSummary = &model.SyncSummary{
		TargetDir: syncRes.TargetDir,
		Uploaded:  syncRes.Uploaded,
		Deleted:   syncRes.Deleted,
		Mode:      syncRes.Mode,
		SourceDir: job.WorkDir,
	}
	// Persist the handoff before Exec so a crash after admission remains tracked.
	job.Status = model.JobStatusQueued
	job.StartedAt = 0
	if err := c.store.UpdateJob(ctx, job); err != nil {
		return err
	}

	mergedEnv := make(map[string]string, len(node.Env)+len(job.Env))
	maps.Copy(mergedEnv, node.Env)
	maps.Copy(mergedEnv, job.Env)

	settings := c.getSettings()
	request := model.WorkerExecRequest{
		ReportSignificantDigits: settings.ReportSignificantDigits,
		RestrictWrites:          settings.RestrictWrites,
		ResourceRoot:            node.ResourceRoot,
		Project:                 plan.project,
		ExecutionID:             execID,
		JobID:                   job.ID,
		BatchID:                 job.BatchID,
		JobName:                 job.Name,
		NodeID:                  node.ID,
		Attempt:                 job.Attempt,
		InjectPython:            job.InjectPython,
		Command:                 job.Command,
		WorkDir:                 syncRes.TargetDir,
		Env:                     mergedEnv,
		GPUs:                    gpus,
		OutputDir:               outputDir,
		ArtifactsDir:            filepath.Join(outputDir, "artifacts"),
		DepOutputs:              c.resolveDepOutputs(ctx, job, node.ID),
	}
	if settings.DiskGuard.Enabled {
		request.DiskGuard = settings.DiskGuard.ForNode(node)
		request.ExtraDiskPaths = node.ExtraDiskPaths
	}
	if len(gpus) > 0 && settings.VRAMGuard.Enabled {
		request.VRAMGuard = &settings.VRAMGuard
	}

	// Only guard the metadata read with resourceLock, never the worker RPC.
	resLock := c.resourceLock(node.ID)
	resLock.RLock()
	request.References, err = c.store.VisibleReferences(ctx, node.ID, plan.project)
	resLock.RUnlock()
	if err == nil {
		_, err = client.Exec(ctx, request)
		if err != nil {
			httpErr, ok := errors.AsType[*transport.HTTPStatusError](err)
			if !ok || httpErr.StatusCode == http.StatusBadGateway || httpErr.StatusCode == http.StatusGatewayTimeout {
				// A lost response can hide a live process. Keep the persisted
				// reservation until the next successful worker status poll.
				log.Printf("awaiting worker confirmation for %s: %v", execID, err)
				c.publishJob(job)
				return nil
			}
			if httpErr.StatusCode == http.StatusConflict {
				return release(nil)
			}
		}
	}
	if err != nil {
		job.Status = model.JobStatusFailed
		job.FailureKind = model.FailureAdmission
		job.FailureReason = fmt.Sprintf("worker exec failed: %v", err)
		job.FinishedAt = model.NowUnix()
		if saveErr := c.store.UpdateJob(ctx, job); saveErr != nil {
			return errors.Join(err, saveErr)
		}
		c.publishJob(job)
		c.handleJobTerminal(ctx, job)
		return err
	}

	job.Status = model.JobStatusRunning
	job.StartedAt = model.NowUnix()
	if err := c.store.UpdateJob(ctx, job); err != nil {
		log.Printf("persist running execution %s after admission: %v", execID, err)
		return nil
	}
	c.publishJob(job)
	return nil
}
