package controller

import (
	"math"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// A cursor is copied before merging so a failed write can replay the same
// visits and timings. Counters from an earlier visit never constrain this one.
type metricCursor struct {
	count                 int
	offset                int64
	incremental           bool
	startAt, startCurrent int64
}

func (c *metricCursor) mergeProgress(p *model.JobProgress, e model.WorkerMetricEntry) {
	if e.Timestamp > 0 {
		p.UpdatedAt = e.Timestamp
	}
	s := e.StageProgress
	if s == nil || s.Current == nil {
		return
	}
	current := *s.Current
	// A stage name is opaque. Changing it or restarting at zero starts a new visit.
	// A duplicate zero is a heartbeat.
	fresh := p.Current == nil || p.Stage != s.Stage || (current == 0 && *p.Current > 0)
	if fresh {
		*p = model.JobProgress{StageIndex: p.StageIndex + 1, UpdatedAt: e.Timestamp, AdvancedAt: e.Timestamp}
		c.startAt, c.startCurrent = e.Timestamp, current
	} else if current < *p.Current {
		// A delayed sample is not an advance or a new visit.
		return
	} else if current > *p.Current && e.Timestamp > p.AdvancedAt {
		gap := e.Timestamp - p.AdvancedAt
		if p.IntervalSec == 0 {
			p.IntervalSec = gap
		} else {
			p.IntervalSec = (3*p.IntervalSec + gap) / 4
		}
		p.AdvancedAt = e.Timestamp
	}
	p.StageProgress = *s
	p.Percent, p.StageETASeconds = nil, 0
	if s.Total == nil {
		return
	}
	percent := math.Round(1e6*float64(current)/float64(*s.Total)) / 1e4
	if !p.Complete() {
		percent = min(percent, 99.9999)
	} else {
		percent = 100
	}
	p.Percent = &percent
	// On resume the first counter is a checkpoint, not work done here.
	if elapsed, done := p.AdvancedAt-c.startAt, current-c.startCurrent; elapsed > 0 && done > 0 && !p.Complete() {
		seconds := math.Ceil(float64(*s.Total-current) * float64(elapsed) / float64(done))
		if seconds < math.MaxInt64 {
			p.StageETASeconds = int64(seconds)
		}
	}
}
