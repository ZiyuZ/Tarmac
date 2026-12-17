package model

import (
	"fmt"
	"strings"
)

// StageProgress is a complete position, never a patch or a job lifecycle event.
// Integer counters must survive a JSON round trip through the dashboard.
type StageProgress struct {
	Stage   string `json:"stage,omitempty"`
	Current *int64 `json:"current,omitempty"`
	Total   *int64 `json:"total,omitempty"`
}

func (s *StageProgress) Normalize() error {
	const maxCounter = 1<<53 - 1
	s.Stage = strings.TrimSpace(s.Stage)
	if s.Stage == "" || s.Current == nil {
		return fmt.Errorf("progress requires stage and current")
	}
	if *s.Current < 0 || *s.Current > maxCounter {
		return fmt.Errorf("current must be a non-negative safe integer")
	}
	if s.Total != nil && (*s.Total <= 0 || *s.Total > maxCounter || *s.Current > *s.Total) {
		return fmt.Errorf("total must be a positive safe integer at least current")
	}
	return nil
}

// JobProgress describes the latest stage visit for a single execution.
// Only the worker process lifecycle determines job status.
type JobProgress struct {
	StageProgress
	StageIndex      int      `json:"stage_index,omitempty"`
	Percent         *float64 `json:"percent,omitempty"`
	StageETASeconds int64    `json:"stage_eta_sec,omitempty"`
	UpdatedAt       int64    `json:"updated_at,omitempty"`
	AdvancedAt      int64    `json:"advanced_at,omitempty"`
	IntervalSec     int64    `json:"interval_sec,omitempty"`
}

func (p *JobProgress) Complete() bool {
	return p.Current != nil && p.Total != nil && *p.Current == *p.Total
}

func (p *JobProgress) Stalled(now int64) bool {
	return p != nil && p.Current != nil && !p.Complete() && p.AdvancedAt > 0 && now-p.AdvancedAt >= min(3600, max(300, p.IntervalSec*3))
}
