package worker

import (
	"math"
	"sync"
)

type cpuSampler struct {
	mu        sync.Mutex
	hasPrev   bool
	prevTotal uint64
	prevIdle  uint64
}

func (c *cpuSampler) sample(total, idle uint64) float64 {
	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.hasPrev {
		c.hasPrev = true
		c.prevTotal = total
		c.prevIdle = idle
		return 0
	}

	totalDelta := total - c.prevTotal
	idleDelta := idle - c.prevIdle
	c.prevTotal = total
	c.prevIdle = idle

	if totalDelta == 0 {
		return 0
	}
	pct := float64(totalDelta-idleDelta) / float64(totalDelta) * 100.0
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return math.Round(pct*10) / 10
}
