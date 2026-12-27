package controller

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/ZiyuZ/Tarmac/internal/gpu"
	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/safefs"
	"github.com/ZiyuZ/Tarmac/internal/syncer"
)

type workspace struct{ nodeID, dir string }

type placement struct {
	queueRevision uint64
	nodeRevision  uint64
	restarting    bool
	project       string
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

type reservations struct {
	projects map[workspace]bool
	gpus     map[string]map[string]bool
}

func (r reservations) reserve(node, dir string, devices []string) {
	if node == "" {
		return
	}
	if dir != "" {
		r.projects[workspace{node, dir}] = true
	}
	if len(devices) > 0 && r.gpus[node] == nil {
		r.gpus[node] = make(map[string]bool)
	}
	for _, id := range devices {
		r.gpus[node][id] = true
	}
}

func (c *Controller) matchNode(job *model.Job, nodes []*model.Node, activeProjects map[workspace]bool, reservedGPUs map[string]map[string]bool) (*placement, []model.QueueReason) {
	return c.matchAvailable(job, nodes, reservations{activeProjects, reservedGPUs}, nil)
}

func (c *Controller) matchAvailable(job *model.Job, nodes []*model.Node, held reservations, loop *nodeLoop) (*placement, []model.QueueReason) {
	var reasons []model.QueueReason
	project := syncer.ResolveProjectName(job.WorkDir)
	for _, node := range nodes {
		if job.NodeReq != "" && job.NodeReq != "auto" && node.ID != job.NodeReq {
			continue
		}
		reason := model.QueueReason{Node: node.ID}
		free, total := node.DiskFreeGB, node.DiskTotalGB
		gpus := node.GPUSnapshot
		targetDir := workspaceDir(node, job.WorkDir, project)
		c.mu.RLock()
		st := c.nodeStatuses[node.ID]
		settings := c.settings
		c.mu.RUnlock()
		if st != nil {
			if st.DiskTotalGB > 0 || st.DiskFreeGB > 0 {
				free, total = st.DiskFreeGB, st.DiskTotalGB
			}
			if st.GPUs != nil {
				gpus = st.GPUs
			}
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
		case loop != nil && loop.busy(node.ID):
			reason.Code = "worker"
		case targetDir != "" && held.projects[workspace{node.ID, targetDir}]:
			reason.Code = "workspace"
		case job.GPUs > 0 && gpuProbeProblem(st) != "":
			reason.Code = "gpu_probe"
		case job.MinDiskGB > 0 && (free > 0 || total > 0) && free < float64(job.MinDiskGB):
			reason.Code = "disk"
			reason.Detail = fmt.Sprintf("%.1f / %d GB", free, job.MinDiskGB)
		default:
			if wait := diskWait(node, st, settings.DiskGuard.ForNode(node), targetDir, free, total); wait.Code != "" {
				reason = wait
			} else if _, ok := c.transport.Client(node.ID); !ok {
				reason.Code = "offline"
			} else {
				ids, why := selectGPUs(job, gpus, held.gpus[node.ID], settings)
				if why.Code == "" {
					return &placement{node: node, gpus: ids, targetDir: targetDir, project: project}, nil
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

func diskWait(node *model.Node, st *model.WorkerStatusResponse, guard model.DiskGuard, target string, free, total float64) model.QueueReason {
	if !guard.Enabled {
		return model.QueueReason{}
	}
	var spaces []model.DiskSpace
	if st != nil {
		spaces = st.DiskSpaces
	}
	// Wait for a fresh sample after adding paths. An explicit unavailable
	// result is a warning, never a zero-space reading.
	for _, path := range node.ExtraDiskPaths {
		if !slices.ContainsFunc(spaces, func(d model.DiskSpace) bool { return d.Path == path }) {
			return model.QueueReason{Node: node.ID, Code: "disk_probe", Detail: path}
		}
	}
	for _, d := range spaces {
		if guard.Low(d) {
			return model.QueueReason{Node: node.ID, Code: "disk", Detail: fmt.Sprintf("%s · %.2f / %d GiB", d.Path, d.FreeGB, guard.MinFreeGB)}
		}
	}
	if len(spaces) == 0 && (total > 0 || free > 0) && free < float64(guard.MinFreeGB) {
		return model.QueueReason{Node: node.ID, Code: "disk", Detail: fmt.Sprintf("%.2f / %d GiB", free, guard.MinFreeGB)}
	}
	// Local jobs may run directly from a source tree outside work_root.
	if node.Kind == model.NodeKindLocal && target != "" {
		if avail, err := safefs.DiskFreeGB(target); err == nil && avail < float64(guard.MinFreeGB) {
			return model.QueueReason{Node: node.ID, Code: "disk", Detail: fmt.Sprintf("%s · %.2f / %d GiB", target, avail, guard.MinFreeGB)}
		}
	}
	return model.QueueReason{}
}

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
	if possible-pending < job.GPUs {
		return nil, model.QueueReason{Code: "vram_capacity", Detail: fmt.Sprintf("GPU %d", pendingIndex)}
	}
	return nil, reason
}
