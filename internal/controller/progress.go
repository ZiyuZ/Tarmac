package controller

import (
	"github.com/ZiyuZ/Tarmac/internal/model"
)

type metricCursor struct {
	count  int
	phases map[string]phaseProgress
}

// Keep maxima per phase so interleaved training and validation reports can't
// make a stationary job appear to advance by alternating between two steps.
type phaseProgress struct {
	epoch, step, percent *float64
	advancedAt, interval int64
}

func metricEpoch(metrics map[string]float64) *float64 {
	if n, ok := metrics["epoch"]; ok {
		return &n
	}
	return nil
}

func (c *metricCursor) mergeProgress(p *model.JobProgress, e model.WorkerMetricEntry) {
	epoch, step := metricEpoch(e.Metrics), e.Step
	// Keep the coordinates from one report together. A previous epoch must
	// not mask a later step-only report. Messages and percentages keep the label.
	if epoch != nil || step != nil {
		p.Epoch, p.Step = epoch, step
	}
	if e.Percent != nil {
		p.Percent = e.Percent
	}
	if e.Message != "" {
		p.Message = e.Message
	}
	if len(e.Metrics) > 1 || (len(e.Metrics) == 1 && epoch == nil) {
		p.Metrics = e.Metrics
	}
	if e.Timestamp > 0 {
		p.UpdatedAt = e.Timestamp
	}

	if epoch == nil && step == nil && e.Percent == nil {
		return
	}

	phase := model.MetricPhase(e.Phase)
	if c.phases == nil {
		c.phases = make(map[string]phaseProgress)
	}
	last := c.phases[phase]
	advanced := false
	if epoch != nil {
		if last.epoch != nil && *epoch < *last.epoch {
			return
		}
		if last.epoch == nil || *epoch > *last.epoch {
			// A new epoch may start its step and percentage at zero.
			last.epoch, last.step, last.percent = epoch, nil, nil
			advanced = true
		}
	}
	if step != nil && (last.step == nil || *step > *last.step) {
		last.step = step
		advanced = true
	}
	if e.Percent != nil && (last.percent == nil || *e.Percent > *last.percent) {
		last.percent = e.Percent
		advanced = true
	}
	if !advanced {
		return
	}
	if e.Timestamp > last.advancedAt {
		if last.advancedAt > 0 {
			gap := e.Timestamp - last.advancedAt
			if last.interval == 0 {
				last.interval = gap
			} else {
				last.interval = (3*last.interval + gap) / 4
			}
		}
		last.advancedAt = e.Timestamp
		if e.Timestamp >= p.AdvancedAt {
			p.AdvancedAt, p.IntervalSec = e.Timestamp, last.interval
		}
	}
	c.phases[phase] = last
}
