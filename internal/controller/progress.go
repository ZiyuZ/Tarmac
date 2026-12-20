package controller

import (
	"context"
	"math"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/transport"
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

type incrementalMetricsClient interface {
	MetricsFrom(ctx context.Context, execID string, afterOffset int64) (entries []model.WorkerMetricEntry, nextOffset int64, incremental bool, err error)
}

func (c *Controller) mergeReports(ctx context.Context, client transport.WorkerClient, job *model.Job, offset workerOffset) error {
	execID := job.ExecutionID

	c.mu.Lock()
	cursor := c.metricCursors[execID]
	c.mu.Unlock()

	var (
		entries     []model.WorkerMetricEntry
		nextOffset  int64
		incremental bool
		err         error
	)
	if ic, ok := client.(incrementalMetricsClient); ok {
		afterOffset := int64(0)
		if cursor.incremental {
			afterOffset = cursor.offset
		}
		entries, nextOffset, incremental, err = ic.MetricsFrom(ctx, execID, afterOffset)
	} else {
		entries, err = client.Metrics(ctx, execID)
	}
	if err != nil {
		return err
	}

	var newEntries []model.WorkerMetricEntry
	if incremental {
		newEntries = entries
	} else {
		if len(entries) <= cursor.count {
			return nil
		}
		newEntries = entries[cursor.count:]
	}
	if len(newEntries) == 0 {
		if incremental && (!cursor.incremental || nextOffset != cursor.offset) {
			c.mu.Lock()
			cursor.incremental = true
			cursor.offset = nextOffset
			c.metricCursors[execID] = cursor
			c.mu.Unlock()
		}
		return nil
	}

	// Replay the ordered execution log on restart. Commit the cursor only after persistence.
	prog := &model.JobProgress{}
	if cursor.count > 0 && job.Progress != nil {
		*prog = *job.Progress
	}
	for i, entry := range newEntries {
		entry.Timestamp = offset.at(entry.Timestamp)
		cursor.mergeProgress(prog, entry)
		if len(entry.Metrics) > 0 || entry.Message != "" || entry.Config != nil || entry.Conclusion != "" {
			if err := c.store.InsertJobMetric(ctx, &model.JobMetric{
				ExecutionID: execID,
				ReportIndex: cursor.count + i + 1,
				Config:      entry.Config,
				Conclusion:  entry.Conclusion,
				JobID:       job.ID,
				Phase:       entry.Phase,
				Step:        entry.Step,
				Message:     entry.Message,
				Metrics:     entry.Metrics,
				CreatedAt:   entry.Timestamp,
			}); err != nil {
				// Leave the cursor unchanged. A replay skips already stored rows.
				return err
			}
		}
	}
	if job.Status != model.JobStatusRunning {
		prog.StageETASeconds = 0
	}
	job.Progress = prog
	if err := c.store.UpdateJob(ctx, job); err != nil {
		return err
	}

	c.mu.Lock()
	cursor.count += len(newEntries)
	if incremental {
		cursor.incremental = true
		cursor.offset = nextOffset
	}
	c.metricCursors[execID] = cursor
	c.mu.Unlock()

	c.events.Publish("job_progress", map[string]any{
		"job_id":       job.ID,
		"batch_id":     job.BatchID,
		"execution_id": execID,
		"progress":     job.Progress,
	})
	return nil
}
