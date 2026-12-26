// Package results computes execution-scoped summaries for HTTP, the dashboard and CLI.
package results

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

//go:embed goals.json
var rules []byte

var minimize, maximize = func() (*regexp.Regexp, *regexp.Regexp) {
	var goals struct{ Min, Max string }
	if err := json.Unmarshal(rules, &goals); err != nil {
		panic(err)
	}
	return regexp.MustCompile("(?i)" + goals.Min), regexp.MustCompile("(?i)" + goals.Max)
}()

func direction(key string) string {
	switch {
	case minimize.MatchString(key):
		return "min"
	case maximize.MatchString(key):
		return "max"
	default:
		return ""
	}
}

type Objective struct {
	Phase string `json:"phase"`
	Key   string `json:"key"`
	Goal  string `json:"goal"`
}

func ParseObjective(name, goal string) (*Objective, error) {
	if name == "" && goal == "" {
		return nil, nil
	}
	phase, key, ok := strings.Cut(name, "/")
	if !ok || strings.TrimSpace(phase) == "" || strings.TrimSpace(key) == "" || key == "epoch" {
		return nil, fmt.Errorf("%w: objective must be phase/metric", model.ErrInvalidInput)
	}
	if goal == "" {
		goal = direction(key)
	}
	if goal != "min" && goal != "max" {
		return nil, fmt.Errorf("%w: specify goal min or max for this objective", model.ErrInvalidInput)
	}
	return &Objective{Phase: model.MetricPhase(phase), Key: key, Goal: goal}, nil
}

// MetricSample holds an observation of one metric in one phase.
// Keep the original coordinates since not every metric updates on every report.
type MetricSample struct {
	Value float64  `json:"value"`
	Epoch *float64 `json:"epoch,omitempty"`
	Step  *float64 `json:"step,omitempty"`
}

type Samples = map[string]map[string]MetricSample
type Observation struct {
	Objective
	MetricSample
	Metrics map[string]float64 `json:"metrics"`
}

type Row struct {
	JobID        string               `json:"job_id"`
	JobName      string               `json:"job_name"`
	Status       model.JobStatus      `json:"status"`
	Node         string               `json:"node,omitempty"`
	PhaseMetrics Samples              `json:"phase_metrics,omitzero"`
	BatchID      string               `json:"batch_id"`
	Attempt      int                  `json:"attempt"`
	ExecutionID  string               `json:"execution_id,omitempty"`
	Duration     *int64               `json:"duration_sec,omitempty"`
	ExitCode     *int                 `json:"exit_code,omitempty"`
	FailureKind  model.FailureKind    `json:"failure_kind,omitempty"`
	Failure      string               `json:"failure_reason,omitempty"`
	Artifacts    []model.ArtifactInfo `json:"artifacts,omitempty"`
	Config       json.RawMessage      `json:"config,omitempty"`
	Conclusion   string               `json:"conclusion,omitempty"`
	Best         Samples              `json:"best,omitempty"`
	Selected     *Observation         `json:"best_observation,omitempty"`
}

type Batch struct {
	BatchID string                  `json:"batch_id"`
	Counts  map[model.JobStatus]int `json:"counts"`
	Rows    []Row                   `json:"rows"`
}

func better(goal string, a, b float64) bool {
	return (goal == "min" && a < b) || (goal == "max" && a > b)
}

func put(samples Samples, phase, key string, sample MetricSample) {
	if samples[phase] == nil {
		samples[phase] = map[string]MetricSample{}
	}
	samples[phase][key] = sample
}

// A repeated numbered observation updates only the keys it supplies. Keep
// unnumbered reports distinct and never combine measurements across phases.
type coordinate struct {
	phase             string
	hasEpoch, hasStep bool
	epoch, step       float64
}

type point struct {
	phase       string
	epoch, step *float64
	values      map[string]float64
}

func Summarize(j *model.Job, reports []*model.JobMetric, objective *Objective, now int64) Row {
	row := Row{
		JobID: j.ID, JobName: j.Name, Status: j.Status, Node: j.AssignedNode, PhaseMetrics: Samples{},
		BatchID: j.BatchID, Attempt: j.Attempt, ExecutionID: j.ExecutionID,
		ExitCode: j.ExitCode, FailureKind: j.FailureKind, Failure: j.FailureReason, Artifacts: j.Artifacts, Best: Samples{},
	}
	end := j.FinishedAt
	if end == 0 && !j.Status.IsTerminal() {
		end = now
	}
	if j.StartedAt > 0 && end >= j.StartedAt {
		d := end - j.StartedAt
		row.Duration = &d
	}
	indexed := map[coordinate]*point{}
	var points []*point
	for _, m := range reports {
		if m.Config != nil {
			row.Config = m.Config
		}
		if m.Conclusion != "" {
			row.Conclusion = m.Conclusion
		}
		epoch, hasEpoch := m.Metrics["epoch"]
		if len(m.Metrics) == 0 || (hasEpoch && len(m.Metrics) == 1) {
			continue
		}
		coord := coordinate{phase: m.Phase, hasEpoch: hasEpoch, epoch: epoch, hasStep: m.Step != nil}
		if m.Step != nil {
			coord.step = *m.Step
		}
		p := indexed[coord]
		if p == nil {
			p = &point{phase: m.Phase, step: m.Step, values: map[string]float64{}}
			if hasEpoch {
				p.epoch = &epoch
			}
			points = append(points, p)
			if hasEpoch || m.Step != nil {
				indexed[coord] = p
			}
		}
		for key, v := range m.Metrics {
			if key == "epoch" {
				continue
			}
			p.values[key] = v
			put(row.PhaseMetrics, m.Phase, key, MetricSample{Value: v, Step: p.step, Epoch: p.epoch})
		}
	}
	goals := map[string]string{}
	for _, p := range points {
		for key, v := range p.values {
			goal, ok := goals[key]
			if !ok {
				goal = direction(key)
				goals[key] = goal
			}
			selected := objective != nil && p.phase == objective.Phase && key == objective.Key
			if selected {
				goal = objective.Goal
			}
			if goal == "" || (!selected && (p.phase == "test" || p.phase == "summary")) {
				continue
			}
			old, found := row.Best[p.phase][key]
			if found && !better(goal, v, old.Value) {
				continue
			}
			sample := MetricSample{Value: v, Epoch: p.epoch, Step: p.step}
			put(row.Best, p.phase, key, sample)
			if selected {
				row.Selected = &Observation{Objective: *objective, MetricSample: sample, Metrics: p.values}
			}
		}
	}
	return row
}

// ValidateSelection allows incomplete batches and makes a misspelled metric visible.
func (o *Objective) ValidateSelection(rows []Row) error {
	if o == nil {
		return nil
	}
	for _, row := range rows {
		if row.Selected != nil {
			return nil
		}
	}
	return fmt.Errorf("%w: no observations for %s/%s in the current executions", model.ErrInvalidInput, o.Phase, o.Key)
}

// Compact keeps a single job's artifacts available for retrieval. With an
// objective, report the selected observation without mixing in other steps.
func (r *Row) Compact(objective *Objective, bulk bool) {
	r.Config = nil
	if bulk {
		r.Artifacts = nil
		r.ExecutionID = ""
	}
	if len(r.PhaseMetrics) == 0 || objective != nil {
		r.PhaseMetrics = nil
	}
	if objective != nil {
		r.Best = nil
	}
}
