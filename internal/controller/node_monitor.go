package controller

import (
	"context"
	"fmt"

	"github.com/ZiyuZ/Tarmac/internal/gpu"
	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/notify"
)

// Sampling and idle event throttling share the connection lifetime.
type nodeTelemetry struct {
	sampledAt, publishedAt int64
	state                  string
}

func (t *nodeTelemetry) due(now, interval int64, state string) (sample, publish bool) {
	if interval <= 0 {
		interval = 30
	}
	sample = t.sampledAt == 0 || now-t.sampledAt >= interval
	publish = t.state != state || now-t.publishedAt >= 5
	if sample {
		t.sampledAt = now
	}
	if publish {
		t.state = state
		t.publishedAt = now
	}
	return sample, publish
}

func (c *Controller) reconcileNode(ctx context.Context, node *model.Node) {
	nc := c.connection(node.ID)
	if !nc.TryLock() {
		return
	}
	client, ok := c.transport.Client(node.ID)
	if !ok && node.AutoConnect {
		c.restoreNode(ctx, node.ID, nc)
		return
	}
	if !ok {
		nc.Unlock()
		return
	}
	nc.Unlock()
	status, err := client.Status(ctx)
	// Stop or edit can race an in-flight poll. Ignore stale replies.
	if !nc.TryLock() {
		return
	}
	if current, ok := c.transport.Client(node.ID); !ok || current != client {
		nc.Unlock()
		return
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
			c.clearNodeStatus(node.ID, nc)
		}
		node.Status = model.NodeStatusOffline
		node.LastError = err.Error()
		_ = c.store.UpdateNodeTelemetry(ctx, node)
		c.publishTelemetry(ctx, node.ID)
		nc.Unlock()
		return
	}

	// An empty poll after all acknowledgements is the safe point to
	// reconnect and replace a compatible worker with the new build.
	if c.transport.Draining(node.ID) && len(status.Running)+len(status.Queued)+len(status.Completed) == 0 {
		c.transport.StopNode(node.ID, false)
		c.clearNodeStatus(node.ID, nc)
		c.restoreNode(ctx, node.ID, nc)
		return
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
	c.mu.Unlock()
	shouldSample, shouldPublish := nc.telemetry.due(now, sampleInterval, stateKey)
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
		c.publishTelemetry(ctx, node.ID)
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

// The poll may predate a pause or edit. Publish the persisted telemetry
// together with the current configuration while the connection is locked.
func (c *Controller) publishTelemetry(ctx context.Context, id string) {
	if current, err := c.store.GetNode(ctx, id); err == nil {
		c.publishNode(current)
	}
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
