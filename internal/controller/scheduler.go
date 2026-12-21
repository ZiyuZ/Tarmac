package controller

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strconv"

	"github.com/ZiyuZ/Tarmac/internal/gpu"
	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
	"github.com/ZiyuZ/Tarmac/internal/syncer"
)

// A placement identifies the workspace the worker will actually modify.
// Different source directories may resolve to the same remote project.
type workspace struct{ nodeID, dir string }
type placement struct {
	queueRevision uint64
	restarting    bool
	project       string
	storageID     string
	node          *model.Node
	gpus          []string
	targetDir     string
}

func workspaceDir(node *model.Node, source, project string) string {
	if source == "" {
		return ""
	}
	if node.Kind == model.NodeKindLocal {
		if real, err := filepath.EvalSymlinks(source); err == nil {
			return real
		}
		return filepath.Clean(source)
	}
	return filepath.Join(node.WorkRoot, project)
}

var errQueueChanged = errors.New("queue changed during scheduling")

func (c *Controller) scheduleQueuedJobs(ctx context.Context) {
	c.queueMu.Lock()
	revision := c.queueRevision
	c.queueMu.Unlock()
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
	activeProjects := make(map[workspace]bool)
	reservedGPUs := make(map[string]map[string]bool)
	for _, j := range allJobs {
		jobByID[j.ID] = j
		if j.Status == model.JobStatusSyncing || j.Status == model.JobStatusRunning || (j.Status == model.JobStatusQueued && j.ExecutionID != "") {
			if j.AssignedNode != "" && j.SyncSummary != nil && j.SyncSummary.TargetDir != "" {
				activeProjects[workspace{j.AssignedNode, j.SyncSummary.TargetDir}] = true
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

	// Schedule restarting jobs ahead of the normal queue, and defer yielded
	// (requeued) jobs behind other queued jobs of the same or higher priority.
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

		candidateNodes := nodes
		if isRestart && pr.preferredNode != "" {
			candidateNodes = preferNode(nodes, pr.preferredNode)
		}
		plan, why := c.matchNode(job, candidateNodes, activeProjects, reservedGPUs)
		if plan == nil {
			reasons[job.ID] = why
			if isRestart {
				c.holdRestartSlot(pr, nodes, activeProjects, reservedGPUs)
			}
			continue
		}

		plan.queueRevision = revision
		plan.restarting = isRestart
		if err := c.dispatchJob(ctx, job, plan); errors.Is(err, errQueueChanged) {
			return
		} else if err == nil {
			node := plan.node
			c.clearYieldsForNode(node.ID)
			if plan.targetDir != "" {
				activeProjects[workspace{node.ID, plan.targetDir}] = true
			}
			if reservedGPUs[node.ID] == nil {
				reservedGPUs[node.ID] = make(map[string]bool)
			}
			for _, g := range plan.gpus {
				reservedGPUs[node.ID][g] = true
			}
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
	// Do not emit a full event on every tick, or replay a stale job after cancellation.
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
	hasYield := false
	for _, job := range queued {
		if job.ExecutionID == "" {
			if pr := c.readyTransition(job.ID); pr != nil {
				transitions[job.ID] = pr
				if !pr.yield {
					restarting = append(restarting, job)
					continue
				}
				hasYield = true
			}
		}
		rest = append(rest, job)
	}
	if len(restarting) == 0 && !hasYield {
		return queued, nil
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
	if hasYield {
		// Within each priority tier, place yielded jobs after non-yielded jobs
		// so equal-priority waiting work can take the freed slot first.
		sort.SliceStable(rest, func(i, j int) bool {
			a, b := rest[i], rest[j]
			if a.Priority != b.Priority {
				return a.Priority > b.Priority
			}
			ay := transitions[a.ID] != nil && transitions[a.ID].yield
			by := transitions[b.ID] != nil && transitions[b.ID].yield
			if ay != by {
				return !ay
			}
			return false
		})
	}
	return append(restarting, rest...), transitions
}

func preferNode(nodes []*model.Node, preferredID string) []*model.Node {
	idx := slices.IndexFunc(nodes, func(n *model.Node) bool { return n.ID == preferredID })
	if idx <= 0 {
		return nodes
	}
	ordered := make([]*model.Node, 0, len(nodes))
	ordered = append(ordered, nodes[idx])
	ordered = append(ordered, nodes[:idx]...)
	ordered = append(ordered, nodes[idx+1:]...)
	return ordered
}

// Reserve the previous node's workspace and GPUs briefly while waiting for a
// stopped process's VRAM to clear, so another queued job cannot steal the slot.
func (c *Controller) holdRestartSlot(pr *pendingRestart, nodes []*model.Node, activeProjects map[workspace]bool, reservedGPUs map[string]map[string]bool) {
	if pr.preferredNode == "" || model.NowUnix()-pr.requestedAt >= restartHoldSeconds {
		return
	}
	idx := slices.IndexFunc(nodes, func(n *model.Node) bool { return n.ID == pr.preferredNode })
	if idx < 0 {
		return
	}
	node := nodes[idx]
	if !node.Enabled || node.Paused || node.Status != model.NodeStatusOnline || c.transport.Draining(node.ID) {
		return
	}
	if pr.targetDir != "" {
		activeProjects[workspace{node.ID, pr.targetDir}] = true
	}
	if len(pr.reservedGPUs) > 0 {
		if reservedGPUs[node.ID] == nil {
			reservedGPUs[node.ID] = make(map[string]bool)
		}
		for _, g := range pr.reservedGPUs {
			reservedGPUs[node.ID][g] = true
		}
	}
}

func (c *Controller) attachQueueReasons(jobs ...*model.Job) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, j := range jobs {
		c.applyPendingTransitionLocked(j)
		if j.Status != model.JobStatusQueued {
			continue
		}
		// The batch flag is authoritative even between scheduler ticks.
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

// Return the first matching node in scheduler order. If none qualify, retain
// one specific constraint per candidate, using the same checks as dispatch.
func (c *Controller) matchNode(job *model.Job, nodes []*model.Node, activeProjects map[workspace]bool, reservedGPUs map[string]map[string]bool) (*placement, []model.QueueReason) {
	var reasons []model.QueueReason
	project := syncer.ResolveProjectName(job.WorkDir)
	for _, node := range nodes {
		if job.NodeReq != "" && job.NodeReq != "auto" && node.ID != job.NodeReq {
			continue
		}
		reason := model.QueueReason{Node: node.ID}
		free := node.DiskFreeGB
		targetDir := workspaceDir(node, job.WorkDir, project)
		c.mu.RLock()
		st := c.nodeStatuses[node.ID]
		settings := c.settings
		c.mu.RUnlock()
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
		case c.transport.Draining(node.ID):
			reason.Code = "upgrading"
		case targetDir != "" && activeProjects[workspace{node.ID, targetDir}]:
			reason.Code = "workspace"
		case job.GPUs > 0 && gpuProbeProblem(st) != "":
			reason.Code = "gpu_probe"
		case job.MinDiskGB > 0 && free > 0 && free < float64(job.MinDiskGB):
			reason.Code = "disk"
			reason.Detail = fmt.Sprintf("%.1f / %d GB", free, job.MinDiskGB)
		default:
			if _, ok := c.transport.Client(node.ID); !ok {
				reason.Code = "offline"
			} else {
				ids, why := selectGPUs(job, node.GPUSnapshot, reservedGPUs[node.ID], settings)
				if why.Code == "" {
					p := &placement{node: node, gpus: ids, targetDir: targetDir, project: project}
					if st != nil {
						p.storageID = st.StorageID
					}
					return p, nil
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
	return nil, reasons
}

// Compare the sample with the worker's own clock. WSL and the controller
// may disagree on wall time.
func gpuProbeProblem(st *model.WorkerStatusResponse) string {
	if st == nil {
		return "pending"
	}
	if st.GPUProbeError != "" {
		return st.GPUProbeError
	}
	if st.GPUSampledAt <= 0 || st.WorkerTime < st.GPUSampledAt || st.WorkerTime-st.GPUSampledAt >= 15 {
		return "no recent GPU sample"
	}
	return ""
}

// Check the original selection against a fresh worker snapshot after sync.
// Never silently swap a reserved device or reuse a failed probe.
func placementStillValid(job *model.Job, ids []string, status *model.WorkerStatusResponse, settings model.Settings) bool {
	if gpuProbeProblem(status) != "" {
		return false
	}
	selected := make([]model.GPUInfo, 0, len(ids))
	for _, device := range status.GPUs {
		if slices.Contains(ids, deviceID(device)) {
			selected = append(selected, device)
		}
	}
	_, why := selectGPUs(job, selected, nil, settings)
	return why.Code == ""
}

func deviceID(g model.GPUInfo) string {
	if g.UUID != "" {
		return g.UUID
	}
	return strconv.Itoa(g.Index)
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
	possible := len(devices)
	var pending, pendingIndex int
	for _, g := range devices {
		// Only a known total below the per-card minimum rules out a GPU
		// permanently. Busy cards and missing samples can still qualify later.
		if g.MemoryTotalMB > 0 && g.MemoryTotalMB < job.MinVRAMMB {
			possible--
			continue
		}
		id := deviceID(g)
		if g.AssignedJobID != "" || reserved[id] {
			continue
		}
		gpu.ApplyVRAMLimit(&g, settings.ExternalGPUBusyPercent)
		if g.VRAMCapacityPending {
			pending++
			pendingIndex = g.Index
			continue
		}
		if g.ExternalBusy {
			reason.Code = "external"
			reason.Detail = fmt.Sprintf("GPU %d · %d / %d MiB > %d%%", g.Index, g.MemoryUsedMB, g.MemoryTotalMB, settings.ExternalGPUBusyPercent)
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
	if possible < job.GPUs {
		return nil, model.QueueReason{Code: "vram_limit", Detail: fmt.Sprintf("%d × %d MiB", job.GPUs, job.MinVRAMMB)}
	}
	// An unmeasured card needs attention only when the job needs it.
	if possible-pending < job.GPUs {
		return nil, model.QueueReason{Code: "vram_capacity", Detail: fmt.Sprintf("GPU %d", pendingIndex)}
	}
	return nil, reason
}
