package controller

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/ZiyuZ/Tarmac/internal/gpu"
	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/syncer"
)

// A placement identifies the workspace the worker will actually modify.
// Different source directories may resolve to the same remote project.
type workspace struct{ nodeID, dir string }
type placement struct {
	queueRevision uint64
	nodeRevision  uint64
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

// Every reservation, including restart holds and in-flight admissions,
// must exclude the same workspaces and devices from later candidates.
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

// Return the first matching node in scheduler order. If none qualify, retain
// one specific constraint per candidate, using the same checks as dispatch.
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
		case loop != nil && loop.busy(node.ID):
			reason.Code = "worker"
		case targetDir != "" && held.projects[workspace{node.ID, targetDir}]:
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
				ids, why := selectGPUs(job, node.GPUSnapshot, held.gpus[node.ID], settings)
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
