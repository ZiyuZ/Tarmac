package results

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

type Delta struct {
	Value   *float64 `json:"value,omitempty"`
	Percent *float64 `json:"percent,omitempty"`
}

type Difference struct {
	JobID     string                      `json:"job_id"`
	Metrics   map[string]map[string]Delta `json:"metrics,omitempty"`
	Duration  *int64                      `json:"duration_sec,omitempty"`
	Changed   []string                    `json:"changed_config_keys,omitempty"`
	Objective *Delta                      `json:"objective,omitempty"`
}

type Winner struct {
	Goal  string   `json:"goal"`
	Value float64  `json:"value"`
	Jobs  []string `json:"job_ids"`
}

type Comparison struct {
	Baseline    string                       `json:"baseline,omitempty"`
	Rows        []Row                        `json:"rows"`
	Differences []Difference                 `json:"differences,omitzero"`
	Winners     map[string]map[string]Winner `json:"winners,omitempty"`
	Objective   *Winner                      `json:"objective_winner,omitempty"`
}

func delta(value, base float64) Delta {
	var result Delta
	diff := value - base
	if !math.IsInf(diff, 0) {
		result.Value = &diff
		if base != 0 {
			pct := diff / math.Abs(base) * 100
			if !math.IsInf(pct, 0) {
				result.Percent = &pct
			}
		}
	}
	return result
}

func (w *Winner) consider(goal, job string, v float64) {
	if len(w.Jobs) == 0 || better(goal, v, w.Value) {
		w.Goal, w.Value, w.Jobs = goal, v, []string{job}
	} else if v == w.Value {
		w.Jobs = append(w.Jobs, job)
	}
}

func config(raw json.RawMessage) (map[string]any, error) {
	if raw == nil {
		return nil, nil
	}
	var data map[string]any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	err := d.Decode(&data)
	return data, err
}

// Compare latest samples across successful executions. A requested objective
// separately ranks each run's best observation, never a mix of different epochs.
func Compare(rows []Row, baseline string) (Comparison, error) {
	var result Comparison
	if len(rows) < 2 {
		return result, fmt.Errorf("%w: comparison requires at least two jobs", model.ErrInvalidInput)
	}
	base := rows[0]
	if baseline != "" {
		i := slices.IndexFunc(rows, func(row Row) bool { return row.JobID == baseline })
		if i < 0 {
			return result, fmt.Errorf("%w: baseline must be a job in the comparison", model.ErrInvalidInput)
		}
		base = rows[i]
	}
	result = Comparison{Baseline: base.JobID, Rows: rows, Winners: make(map[string]map[string]Winner)}
	before, err := config(base.Config)
	if err != nil {
		return result, err
	}
	for _, row := range rows {
		d := Difference{JobID: row.JobID, Metrics: make(map[string]map[string]Delta)}
		for phase, metrics := range row.PhaseMetrics {
			for key, sample := range metrics {
				goal := direction(key)
				if row.Selected != nil && row.Selected.Phase == phase && row.Selected.Key == key {
					goal = row.Selected.Goal
				}
				if goal != "" && row.Status == model.JobStatusSucceeded {
					if result.Winners[phase] == nil {
						result.Winners[phase] = map[string]Winner{}
					}
					w := result.Winners[phase][key]
					w.consider(goal, row.JobID, sample.Value)
					result.Winners[phase][key] = w
				}
				if ref, ok := base.PhaseMetrics[phase][key]; ok {
					if d.Metrics[phase] == nil {
						d.Metrics[phase] = map[string]Delta{}
					}
					d.Metrics[phase][key] = delta(sample.Value, ref.Value)
				}
			}
		}
		if row.Selected != nil {
			if row.Status == model.JobStatusSucceeded {
				if result.Objective == nil {
					result.Objective = &Winner{}
				}
				result.Objective.consider(row.Selected.Goal, row.JobID, row.Selected.Value)
			}
			if base.Selected != nil {
				diff := delta(row.Selected.Value, base.Selected.Value)
				d.Objective = &diff
			}
		}
		if row.JobID == base.JobID {
			continue
		}
		if row.Duration != nil && base.Duration != nil {
			diff := *row.Duration - *base.Duration
			d.Duration = &diff
		}
		after, err := config(row.Config)
		if err != nil {
			return result, err
		}
		for k, v := range before {
			if x, ok := after[k]; !ok || !reflect.DeepEqual(x, v) {
				d.Changed = append(d.Changed, k)
			}
		}
		for k := range after {
			if _, ok := before[k]; !ok {
				d.Changed = append(d.Changed, k)
			}
		}
		slices.Sort(d.Changed)
		result.Differences = append(result.Differences, d)
	}
	return result, nil
}

// Compact keeps the values used for ranking. A baseline explicitly requests
// numeric deltas. Configuration differences are available in the full report.
func (c *Comparison) Compact(objective *Objective, explicitBaseline bool) {
	for i := range c.Rows {
		c.Rows[i].Compact(objective, true)
		c.Rows[i].Best = nil
	}
	if objective != nil {
		c.Winners = nil
	}
	if !explicitBaseline {
		c.Differences = nil
		c.Baseline = ""
		return
	}
	for i := range c.Differences {
		d := &c.Differences[i]
		d.Changed = nil
		if objective != nil {
			d.Metrics = nil
		}
	}
}
