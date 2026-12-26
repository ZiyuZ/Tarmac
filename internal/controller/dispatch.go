package controller

import (
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"log"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/transport"
)

// Keep a reference snapshot valid through worker admission and serialize edits
// with checks against the same node’s managed names.
func (c *Controller) resourceLock(id string) *sync.RWMutex {
	return &c.resourceLocks[crc32.ChecksumIEEE([]byte(id))%uint32(len(c.resourceLocks))]
}

// Bound lock storage while allowing cancellation of unrelated jobs during a
// worker request. Never hold a dispatch lock during workspace synchronization.
func (c *Controller) dispatchLock(id string) *sync.Mutex {
	return &c.dispatchLocks[crc32.ChecksumIEEE([]byte(id))%uint32(len(c.dispatchLocks))]
}

// Serialize a pause with the final handoff to the worker, without blocking
// queue changes while project files are syncing or a job is running.
func (c *Controller) batchDispatchLock(id string) *sync.Mutex {
	return &c.batchLocks[crc32.ChecksumIEEE([]byte(id))%uint32(len(c.batchLocks))]
}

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

// A move or an edit invalidates the entire scheduling pass, even if this
// job kept its old priority. Release before syncing or handling a failure.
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
	job.StorageID = plan.storageID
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

// resolveDepOutputs returns a map of upstream dependency job name (or job ID on
// cross-batch name collisions) to its output directory when it ran on the same node.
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
	if plan.storageID == "" {
		return errors.New("worker storage identity is unavailable")
	}
	job, err := c.claimJob(ctx, candidate, plan)
	if err != nil {
		return err
	}
	if loop != nil {
		loop.start(ctx, node.ID, false, func() {
			if err := c.finishDispatch(ctx, job, plan, client); err == nil {
				c.clearYieldsForNode(node.ID)
			} else if ctx.Err() == nil && !errors.Is(err, errQueueChanged) {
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
		// Status reads the worker cache, never a synchronous nvidia-smi call.
		status, _ = client.Status(ctx)
	}
	lock := c.dispatchLock(job.ID)
	lock.Lock()
	defer lock.Unlock()
	batchLock := c.batchDispatchLock(job.BatchID)
	batchLock.Lock()
	defer batchLock.Unlock()
	// A cancellation, retry or batch pause may have arrived during sync.
	current, readErr := c.store.GetJob(ctx, job.ID)
	if readErr != nil {
		return readErr
	}
	if current.Status != model.JobStatusSyncing || current.ExecutionID != execID {
		return errors.New("job is no longer awaiting execution")
	}
	job = current
	if c.markRestartReady(job.ID, execID) {
		// A restart arrived while syncing stale files. Release without launching
		// so the next scheduler pass re-syncs fresh code immediately.
		job.ResetForQueue()
		job.Attempt--
		if saveErr := c.store.UpdateJob(ctx, job); saveErr != nil {
			return saveErr
		}
		c.publishJob(job)
		return errQueueChanged
	}
	// A pause, edit or stop that completed before this handoff invalidates
	// the transfer. Keep the retry budget, even if stopping broke the sync.
	c.queueMu.Lock()
	changed := plan.nodeRevision != c.connection(node.ID).revision
	c.queueMu.Unlock()
	currentClient, connected := c.transport.Client(node.ID)
	invalidated := changed || !connected || currentClient != client || (!plan.restarting && job.BatchPaused)
	if err != nil && !invalidated {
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
	if err == nil {
		job.WorkspaceCleaned = job.CleanWorkspace
	}
	if invalidated || (job.GPUs > 0 && !placementStillValid(job, gpus, status, c.getSettings())) {
		// No process started. Release the reservation without spending a retry.
		job.ResetForQueue()
		job.Attempt--
		if err := c.store.UpdateJob(ctx, job); err != nil {
			return err
		}
		if plan.restarting {
			c.setRestart(job.ID, &pendingRestart{
				preferredNode: node.ID,
				reservedGPUs:  slices.Clone(gpus),
				targetDir:     plan.targetDir,
				requestedAt:   model.NowUnix(),
			})
		}
		c.publishJob(job)
		if invalidated {
			return errQueueChanged
		}
		return errors.New("GPU placement changed during sync")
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
	// Persist the handoff before Exec. A queued job with an execution ID
	// retains its reservation and routes cancellation to the worker even
	// if the subsequent running-state write fails.
	job.Status = model.JobStatusQueued
	job.StartedAt = 0
	if err := c.store.UpdateJob(ctx, job); err != nil {
		return err
	}

	mergedEnv := make(map[string]string)
	for k, v := range node.Env {
		mergedEnv[k] = v
	}
	for k, v := range job.Env {
		mergedEnv[k] = v
	}

	depOutputs := c.resolveDepOutputs(ctx, job, node.ID)

	settings := c.getSettings()
	request := model.WorkerExecRequest{
		ReportSignificantDigits: settings.ReportSignificantDigits,
		RestrictWrites:          settings.RestrictWrites,

		ResourceRoot: node.ResourceRoot,
		Project:      plan.project,
		StorageID:    job.StorageID,
		ExecutionID:  execID,
		JobID:        job.ID,
		BatchID:      job.BatchID,
		JobName:      job.Name,
		NodeID:       node.ID,
		Attempt:      job.Attempt,
		InjectPython: job.InjectPython,
		Command:      job.Command,
		WorkDir:      syncRes.TargetDir,
		Env:          mergedEnv,
		GPUs:         gpus,
		OutputDir:    outputDir,
		ArtifactsDir: filepath.Join(outputDir, "artifacts"),
		DepOutputs:   depOutputs,
	}
	if len(gpus) > 0 && settings.VRAMGuard.Enabled {
		request.VRAMGuard = &settings.VRAMGuard
	}
	// Snapshot the selected node's references after sync, without persisting
	// machine-specific paths in the submitted job or carrying them into retries.
	var execResp *model.WorkerExecResponse
	resources := c.resourceLock(node.ID)
	resources.RLock()
	request.References, err = c.store.VisibleReferences(ctx, node.ID, plan.project)
	if err == nil {
		execResp, err = client.Exec(ctx, request)
	}
	resources.RUnlock()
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

	if execResp == nil || execResp.Status != "queued" {
		job.Status = model.JobStatusRunning
		job.StartedAt = model.NowUnix()
		if err := c.store.UpdateJob(ctx, job); err != nil {
			// Admission succeeded. The scheduler must reserve this GPU and
			// workspace for the rest of the pass. Status polling repairs the row.
			log.Printf("persist running execution %s after admission: %v", execID, err)
			return nil
		}
	}
	c.publishJob(job)
	return nil
}
