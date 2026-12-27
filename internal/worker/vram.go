package worker

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// The existing serial probe owns one timer per running execution and GPU.
func (s *Server) probeGPUs(ctx context.Context) ([]model.GPUInfo, error) {
	devices, err := s.detector.Detect(ctx)
	if err != nil || ctx.Err() != nil {
		devices = nil // A failed sample breaks every streak.
	}
	now := time.Now()
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, ex := range s.execs {
		if guard := ex.req.VRAMGuard; guard != nil && guard.Enabled {
			ex.checkVRAM(devices, now)
		}
	}
	return devices, err
}

func (ex *execution) checkVRAM(devices []model.GPUInfo, now time.Time) {
	ex.mu.Lock()
	defer ex.mu.Unlock()
	if ex.cmd == nil || ex.cancelled || ex.vramTrip != nil || ex.diskTrip != nil {
		return
	}
	guard := ex.req.VRAMGuard
	var longest *model.VRAMTrip
	var next map[string]time.Time
	for _, g := range devices {
		id := g.UUID
		if id == "" {
			id = strconv.Itoa(g.Index)
		}
		if !slices.Contains(ex.req.GPUs, id) || !guard.Reached(g.MemoryUsedMB, g.MemoryTotalMB) {
			continue
		}
		start, ok := ex.vramSince[id]
		if !ok || now.Sub(ex.vramSample) > 5*time.Second {
			start = now
		}
		if next == nil {
			next = make(map[string]time.Time)
		}
		next[id] = start
		seconds := int(now.Sub(start) / time.Second)
		if longest == nil || seconds > longest.Seconds {
			longest = &model.VRAMTrip{GPU: g.Index, UsedMB: g.MemoryUsedMB, TotalMB: g.MemoryTotalMB,
				Percent: guard.Percent, Seconds: seconds, PauseBatch: guard.PauseBatch}
		}
	}
	ex.vramSince, ex.vramSample = next, now
	ex.activity.VRAMOverLimit = longest
	if longest != nil && longest.Seconds >= guard.Seconds && killProcessTree(ex.pgid) {
		ex.vramTrip = longest
	}
}
