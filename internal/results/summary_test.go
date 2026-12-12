package results

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestSummarizeObservation(t *testing.T) {
	objective, err := ParseObjective(" Val /loss", "")
	if err != nil {
		t.Fatal(err)
	}
	step := 10.0
	reports := []*model.JobMetric{
		{Config: json.RawMessage(`{"old":1}`), Conclusion: "old"},
		{Phase: "val", Step: &step, Metrics: map[string]float64{"epoch": 1, "loss": 0.01}},
		{Phase: "train", Step: &step, Metrics: map[string]float64{"epoch": 1, "loss": 0.04}},
		{Phase: "val", Step: &step, Metrics: map[string]float64{"epoch": 1, "loss": 0.3}},
		{Phase: "val", Step: &step, Metrics: map[string]float64{"epoch": 2, "loss": 0.2}},
		{Phase: "val", Step: &step, Metrics: map[string]float64{"epoch": 2, "AP": 0.4}},
		{Phase: "val", Step: &step, Metrics: map[string]float64{"epoch": 3, "loss": 0.5, "AP": 0.9}},
		{Phase: "val", Metrics: map[string]float64{"epoch": 4}},
		{Phase: "test", Metrics: map[string]float64{"AP": 0.7}},
		{Config: json.RawMessage(`{}`), Conclusion: "done"},
	}
	row := Summarize(&model.Job{StartedAt: 11, Status: model.JobStatusRunning}, reports, objective, 55)
	if row.Selected == nil || row.Selected.Value != 0.2 || row.Selected.Metrics["AP"] != 0.4 || *row.Selected.Epoch != 2 || *row.Selected.Step != step || len(row.Selected.Metrics) != 2 {
		t.Fatalf("wrong observation: %+v", row.Selected)
	}
	if row.Best["test"] != nil || row.Best["train"]["loss"].Value != 0.04 || row.PhaseMetrics["val"]["loss"].Value != 0.5 || row.Conclusion != "done" || string(row.Config) != "{}" || *row.Duration != 44 {
		t.Fatalf("wrong summary: %+v", row)
	}
	for _, name := range []string{"", "foo", "val/epoch", "val/custom", " /AP"} {
		if obj, err := ParseObjective(name, ""); name != "" && err == nil || name == "" && obj != nil {
			t.Errorf("unexpected objective %q: %v", name, obj)
		}
	}
}

func TestCompareBaselineAndWinners(t *testing.T) {
	objective, err := ParseObjective("build/cost", "max")
	if err != nil {
		t.Fatal(err)
	}
	makeRow := func(id, config string, value float64, status model.JobStatus) Row {
		return Summarize(&model.Job{ID: id, Status: status}, []*model.JobMetric{
			{Phase: "build", Config: json.RawMessage(config), Metrics: map[string]float64{"cost": value, "loss": value}},
			{Phase: "build", Metrics: map[string]float64{"AP": 0.9}},
		}, objective, 0)
	}
	base := makeRow("base", `{"a":{"v":[1],"b":4},"n":null,"id":9007199254740993}`, 0, model.JobStatusSucceeded)
	next := makeRow("next", `{"a":{"b":4,"v":[1]},"x":0,"id":9007199254740992}`, 2, model.JobStatusSucceeded)
	failed := makeRow("bad", `{}`, 8, model.JobStatusFailed)
	out, err := Compare([]Row{next, failed, base}, "base")
	if err != nil {
		t.Fatal(err)
	}
	d := out.Differences[0]
	if out.Baseline != "base" || d.JobID != "next" || !slices.Equal(d.Changed, []string{"id", "n", "x"}) || d.Objective.Percent != nil || *d.Objective.Value != 2 {
		t.Fatalf("wrong delta: %+v", d)
	}
	if out.Objective.Jobs[0] != "next" || out.Winners["build"]["cost"].Value != 2 || len(next.Selected.Metrics) != 2 || len(out.Winners["build"]["AP"].Jobs) != 2 {
		t.Fatalf("wrong winners: %+v", out)
	}
	if delta(-3, -2).Percent == nil || *delta(-3, -2).Percent != -50 {
		t.Fatal("negative baseline")
	}
}
