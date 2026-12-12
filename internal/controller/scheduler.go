package controller

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"

	"github.com/ZiyuZ/Tarmac/internal/gpu"
	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func (c *Controller) scheduleQueuedJobs(ctx context.Context) {
	queued, err := c.store.ListJobs(ctx, store.JobFilter{Status: model.JobStatusQueued})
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
	allJobs, err := c.store.ListJobs(ctx, store.JobFilter{})
	if err != nil {
		return
	}

	jobByID := make(map[string]*model.Job, len(allJobs))
	// Track active (node, workDir) pairs and reserved GPUs in this scheduling pass.
	activeProjects := make(map[string]bool)
	reservedGPUs := make(map[string]map[string]bool)
	for _, j := range allJobs {
		jobByID[j.ID] = j
		if j.Status == model.JobStatusSyncing || j.Status == model.JobStatusRunning || (j.Status == model.JobStatusQueued && j.ExecutionID != "") {
			if j.AssignedNode != "" && j.WorkDir != "" {
				activeProjects[j.AssignedNode+"|"+j.WorkDir] = true
			}
			if j.AssignedNode != "" {
				if reservedGPUs[j.AssignedNode] == nil {
					reservedGPUs[j.AssignedNode] = make(map[string]bool)
				}
				for _, g := range j.AssignedGPUs {
					reservedGPUs[j.AssignedNode][g] = true
				}
			}
		}
	}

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

	reasons := make(map[string][]model.QueueReason)
	for _, job := range queued {
		if job.ExecutionID != "" {
			reasons[job.ID] = []model.QueueReason{{Code: "worker", Node: job.AssignedNode}}
			continue
		}
		waiting, blocked := pendingDependency(job, jobByID)
		if blocked {
			job.Status = model.JobStatusBlocked
			job.FailureReason = "upstream dependency failed"
			job.FinishedAt = model.NowUnix()
			_ = c.store.UpdateJob(ctx, job)
			c.events.Publish("job_updated", job)
			c.notify.OnJobTerminal(ctx, job)
			continue
		}
		if waiting != "" {
			reasons[job.ID] = []model.QueueReason{{Code: "dependency", Detail: waiting}}
			continue
		}

		node, gpus, why := c.matchNode(job, nodes, activeProjects, reservedGPUs)
		if node == nil {
			reasons[job.ID] = why
			continue
		}

		if err := c.dispatchJob(ctx, job, node, gpus); err == nil {
			if job.WorkDir != "" {
				activeProjects[node.ID+"|"+job.WorkDir] = true
			}
			if reservedGPUs[node.ID] == nil {
				reservedGPUs[node.ID] = make(map[string]bool)
			}
			for _, g := range gpus {
				reservedGPUs[node.ID][g] = true
			}
		}
	}
	c.mu.Lock()
	previous := c.queueReasons
	c.queueReasons = reasons
	c.mu.Unlock()
	// Do not emit a full event on every tick, or replay a stale job after cancellation.
	for _, j := range queued {
		if reason := reasons[j.ID]; len(reason) > 0 && !slices.Equal(previous[j.ID], reason) {
			current, err := c.store.GetJob(ctx, j.ID)
			if err == nil && current.Status == model.JobStatusQueued && current.ExecutionID == j.ExecutionID {
				current.QueueReasons = reason
				c.events.Publish("job_updated", current)
			}
		}
	}
}

func (c *Controller) attachQueueReasons(jobs ...*model.Job) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, j := range jobs {
		if j.Status == model.JobStatusQueued {
			j.QueueReasons = c.queueReasons[j.ID]
		}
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

// Return the first matching node in scheduler order. If none qualify, retain
// one specific constraint per candidate, using the same checks as dispatch.
func (c *Controller) matchNode(job *model.Job, nodes []*model.Node, activeProjects map[string]bool, reservedGPUs map[string]map[string]bool) (*model.Node, []string, []model.QueueReason) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	var reasons []model.QueueReason
	for _, node := range nodes {
		if job.NodeReq != "" && job.NodeReq != "auto" && node.ID != job.NodeReq {
			continue
		}
		reason := model.QueueReason{Node: node.ID}
		free := node.DiskFreeGB
		st := c.nodeStatuses[node.ID]
		if st != nil && st.DiskFreeGB > 0 {
			free = st.DiskFreeGB
		}
		switch {
		case !hasAllTags(node.Tags, job.RequireTags):
			reason.Code = "tags"
		case !node.Enabled:
			reason.Code = "disabled"
		case node.Paused:
			reason.Code = "paused"
		case node.Status != model.NodeStatusOnline:
			reason.Code = "offline"
		case job.WorkDir != "" && activeProjects[node.ID+"|"+job.WorkDir]:
			reason.Code = "workspace"
		case job.GPUs > 0 && st != nil && st.GPUProbeError != "":
			reason.Code = "gpu_probe"
		case job.MinDiskGB > 0 && free > 0 && free < float64(job.MinDiskGB):
			reason.Code = "disk"
			reason.Detail = fmt.Sprintf("%.1f / %d GB", free, job.MinDiskGB)
		default:
			if _, ok := c.transport.Client(node.ID); !ok {
				reason.Code = "offline"
			} else {
				ids, why := selectGPUs(job, node.GPUSnapshot, reservedGPUs[node.ID], c.settings)
				if why.Code == "" {
					return node, ids, nil
				}
				reason = why
				reason.Node = node.ID
			}
		}
		reasons = append(reasons, reason)
	}
	if len(reasons) == 0 {
		reasons = append(reasons, model.QueueReason{Code: "no_node", Detail: job.NodeReq})
	}
	return nil, nil, reasons
}

func selectGPUs(job *model.Job, devices []model.GPUInfo, reserved map[string]bool, settings model.Settings) ([]string, model.QueueReason) {
	if job.GPUs == 0 {
		return nil, model.QueueReason{}
	}
	if len(devices) < job.GPUs {
		return nil, model.QueueReason{Code: "gpu_count", Detail: fmt.Sprintf("%d / %d", len(devices), job.GPUs)}
	}
	var available []string
	reason := model.QueueReason{Code: "gpu_busy"}
	for _, g := range devices {
		id := g.UUID
		if id == "" {
			id = strconv.Itoa(g.Index)
		}
		if g.AssignedJobID != "" || reserved[id] {
			continue
		}
		if gpu.ExternallyBusy(g, settings.ExternalGPUBusyPercent, settings.ExternalGPUBusyMB) {
			reason.Code = "external"
			reason.Detail = fmt.Sprintf("GPU %d · %d > %d MiB", g.Index, g.MemoryUsedMB, settings.ExternalGPUBusyMB)
			if settings.ExternalGPUBusyPercent > 0 && g.MemoryTotalMB > 0 {
				reason.Detail = fmt.Sprintf("GPU %d · %d / %d MiB > %d%%", g.Index, g.MemoryUsedMB, g.MemoryTotalMB, settings.ExternalGPUBusyPercent)
			}
			continue
		}
		if g.MemoryFreeMB < job.MinVRAMMB {
			reason = model.QueueReason{Code: "vram", Detail: fmt.Sprintf("GPU %d · %d / %d MiB", g.Index, g.MemoryFreeMB, job.MinVRAMMB)}
			continue
		}
		available = append(available, id)
		if len(available) == job.GPUs {
			return available, model.QueueReason{}
		}
	}
	return nil, reason
}
