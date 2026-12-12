package worker

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/gpu"
	"github.com/ZiyuZ/Tarmac/internal/model"
)

// One sequential probe per worker. Even if the kernel never reaps a process
// after SIGKILL, no request waits on it and no further processes accumulate.
type gpuCache struct {
	mu        sync.RWMutex
	devices   []model.GPUInfo
	deadline  time.Time
	sampledAt int64
	lastError string
}

func (c *gpuCache) run(ctx context.Context, interval, timeout time.Duration, probe func(context.Context) ([]model.GPUInfo, error)) {
	for ctx.Err() == nil {
		deadline := time.Now().Add(timeout)
		c.mu.Lock()
		c.deadline = deadline
		c.mu.Unlock()

		runCtx, cancel := context.WithDeadline(ctx, deadline)
		devices, err := probe(runCtx)
		if runCtx.Err() != nil {
			err = runCtx.Err()
		}
		cancel()
		c.mu.Lock()
		c.deadline = time.Time{}
		if err != nil {
			c.lastError = err.Error()
		} else {
			c.devices = devices
			c.sampledAt = time.Now().Unix()
			c.lastError = ""
		}
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

func (c *gpuCache) snapshot(owners map[string]string, threshold int) ([]model.GPUInfo, int64, string) {
	c.mu.RLock()
	devices := append([]model.GPUInfo{}, c.devices...)
	sampledAt, problem, deadline := c.sampledAt, c.lastError, c.deadline
	c.mu.RUnlock()
	if !deadline.IsZero() && time.Now().After(deadline) {
		problem = "nvidia-smi timed out"
	} else if sampledAt == 0 && problem == "" {
		problem = "pending"
	}
	// Ownership must reflect the current job list even if telemetry is stale.
	percent := 0
	if threshold <= 0 {
		percent = gpu.DefaultExternalBusyPercent
		threshold = gpu.DefaultExternalBusyThresholdMB
	}
	for i, g := range devices {
		owner := owners[g.UUID]
		if owner == "" {
			owner = owners[strconv.Itoa(g.Index)]
		}
		devices[i].AssignedJobID = owner
		devices[i].ExternalBusy = gpu.ExternallyBusy(devices[i], percent, threshold)
	}
	return devices, sampledAt, problem
}
