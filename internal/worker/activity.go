package worker

import (
	"context"
	"os"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

type groupSample struct {
	ticks, writes      uint64
	trackIO, ioMissing bool
	members, stopped   int
	blocked            bool
}

// One sampler for all jobs. Never wait for procfs or the workspace filesystem
// in /status or while holding locks used by the execution lifecycle.
func (s *Server) monitorActivity(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.sampleActivity()
		}
	}
}

func (s *Server) sampleActivity() {
	s.mu.RLock()
	active := make([]*execution, 0, len(s.execs))
	groups := make(map[int]*groupSample)
	for _, ex := range s.execs {
		ex.mu.Lock()
		if !ex.done && ex.pgid > 0 {
			active = append(active, ex)
			groups[ex.pgid] = &groupSample{trackIO: ex.req.DiskGuard.Enabled}
		}
		ex.mu.Unlock()
	}
	s.mu.RUnlock()
	if len(active) == 0 {
		return
	}

	now := model.NowUnix()
	readGroups(groups)
	for _, ex := range active {
		low := ex.lowDisk()
		var logAt int64
		if info, err := os.Stat(ex.logPath); err == nil && info.Size() > 0 {
			logAt = info.ModTime().Unix()
		}
		ex.mu.Lock()
		if !ex.done {
			group := groups[ex.pgid]
			ex.recordActivity(now, logAt, group)
			if group.trackIO {
				ex.checkDisk(low, group)
			}
		}
		ex.mu.Unlock()
	}
}

func (ex *execution) recordActivity(now, logAt int64, group *groupSample) {
	a := &ex.activity
	a.SampledAt = now
	if logAt > 0 {
		a.LogAt = logAt
	}
	if a.ProcessSampled && group.ticks > ex.previousTicks {
		a.CPUAt = now
	}
	ex.previousTicks = group.ticks
	a.ProcessSampled = group.members > 0
	a.Stopped = a.ProcessSampled && group.stopped == group.members
	if !group.blocked {
		a.BlockedSince = 0
	} else if a.BlockedSince == 0 {
		a.BlockedSince = now
	}
}
