package controller

import (
	"context"
	"errors"
	"slices"
	"sort"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

var errQueueChanged = errors.New("queue changed during scheduling")

func (c *Controller) scheduleQueuedJobs(ctx context.Context) { c.schedule(ctx, nil) }

func (c *Controller) schedule(ctx context.Context, loop *nodeLoop) {
	c.queueMu.Lock()
	revision := c.queueRevision
	c.queueMu.Unlock()
	queued, related, err := c.store.SchedulingSnapshot(ctx)
	if err != nil {
		return
	}
	if len(queued) == 0 {
		c.mu.Lock()
		c.queueReasons = nil
		c.mu.Unlock()
		return
	}

	nodes, err := c.store.ListNodes(ctx)
	if err != nil {
		return
	}

	jobByID := make(map[string]*model.Job, len(related)+len(queued))
	for _, j := range queued {
		jobByID[j.ID] = j
	}
	for _, j := range related {
		jobByID[j.ID] = j
	}
	held := reservations{make(map[workspace]bool), make(map[string]map[string]bool)}
	for _, j := range jobByID {
		if j.Status == model.JobStatusSyncing || j.Status == model.JobStatusRunning || (j.Status == model.JobStatusQueued && j.ExecutionID != "") {
			var dir string
			if j.SyncSummary != nil {
				dir = j.SyncSummary.TargetDir
			}
			held.reserve(j.AssignedNode, dir, j.AssignedGPUs)
		}
	}
	c.pruneRestarts(jobByID)

	// Sort candidate nodes: IsDefault DESC, Priority DESC, ID ASC.
	sort.SliceStable(nodes, func(i, j int) bool {
		if nodes[i].IsDefault != nodes[j].IsDefault {
			return nodes[i].IsDefault
		}
		if nodes[i].Priority != nodes[j].Priority {
			return nodes[i].Priority > nodes[j].Priority
		}
		return nodes[i].ID < nodes[j].ID
	})

	queued, restartMap := c.orderQueuedForSchedule(queued)

	reasons := make(map[string][]model.QueueReason)
	for _, job := range queued {
		if job.ExecutionID != "" {
			reasons[job.ID] = []model.QueueReason{{Code: "worker", Node: job.AssignedNode}}
			continue
		}
		pr := restartMap[job.ID]
		isRestart := pr != nil && !pr.yield
		dependency, blocked := pendingDependency(job, jobByID)
		if blocked {
			c.blockDependent(ctx, dependency, job.ID)
			continue
		}
		if job.BatchPaused && !isRestart {
			reasons[job.ID] = []model.QueueReason{{Code: "batch_paused"}}
			continue
		}
		if dependency != "" {
			reasons[job.ID] = []model.QueueReason{{Code: "dependency", Detail: dependency}}
			continue
		}

		plan, why := c.matchAvailable(job, nodes, held, loop)
		if plan == nil {
			reasons[job.ID] = why
			continue
		}
		if loop != nil && loop.full() {
			reasons[job.ID] = []model.QueueReason{{Code: "worker", Node: plan.node.ID}}
			continue
		}
		plan.queueRevision = revision
		plan.restarting = isRestart
		if err := c.startDispatch(ctx, job, plan, loop); errors.Is(err, errQueueChanged) {
			return
		} else if err == nil {
			held.reserve(plan.node.ID, plan.targetDir, plan.gpus)
		}
	}

	c.queueMu.Lock()
	if revision != c.queueRevision {
		c.queueMu.Unlock()
		return
	}
	c.mu.Lock()
	previous := c.queueReasons
	c.queueReasons = reasons
	c.mu.Unlock()
	c.queueMu.Unlock()

	for _, j := range queued {
		if reason := reasons[j.ID]; len(reason) > 0 && !slices.Equal(previous[j.ID], reason) {
			current, err := c.store.GetJob(ctx, j.ID)
			if err == nil && current.Status == model.JobStatusQueued && current.ExecutionID == j.ExecutionID && current.ConfigRevision == j.ConfigRevision {
				current.QueueReasons = reason
				c.publishJob(current)
			}
		}
	}
}

func (c *Controller) orderQueuedForSchedule(queued []*model.Job) ([]*model.Job, map[string]*pendingRestart) {
	var restarting, rest []*model.Job
	transitions := make(map[string]*pendingRestart)
	for _, job := range queued {
		if job.ExecutionID == "" {
			if pr := c.readyTransition(job.ID); pr != nil {
				transitions[job.ID] = pr
				if !pr.yield {
					restarting = append(restarting, job)
					continue
				}
			}
		}
		rest = append(rest, job)
	}
	if len(restarting) == 0 {
		return queued, transitions
	}
	if len(restarting) > 1 {
		sort.SliceStable(restarting, func(i, j int) bool {
			a, b := transitions[restarting[i].ID], transitions[restarting[j].ID]
			if a.requestedAt != b.requestedAt {
				return a.requestedAt < b.requestedAt
			}
			return restarting[i].ID < restarting[j].ID
		})
	}
	return append(restarting, rest...), transitions
}

func (c *Controller) attachQueueReasons(jobs ...*model.Job) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, j := range jobs {
		c.applyPendingTransitionLocked(j)
		if j.Status != model.JobStatusQueued {
			continue
		}
		reasons := c.queueReasons[j.ID]
		if j.BatchPaused && j.ExecutionID == "" && !j.Restarting {
			reasons = []model.QueueReason{{Code: "batch_paused"}}
		} else if len(reasons) > 0 && reasons[0].Code == "batch_paused" {
			reasons = nil
		}
		j.QueueReasons = reasons
	}
}

func pendingDependency(job *model.Job, jobByID map[string]*model.Job) (waiting string, blocked bool) {
	for _, depID := range job.DependsOn {
		dep, ok := jobByID[depID]
		if !ok {
			return depID, true
		}
		switch dep.Status {
		case model.JobStatusSucceeded:
			continue
		case model.JobStatusFailed, model.JobStatusCancelled, model.JobStatusBlocked:
			return depID, true
		default:
			if waiting == "" {
				waiting = depID
			}
		}
	}
	return waiting, false
}
