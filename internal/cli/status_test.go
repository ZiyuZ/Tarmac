package cli

import (
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestStageText(t *testing.T) {
	var current int64
	s := model.StageProgress{Stage: "export", Current: &current}
	if got := stageText(s, nil, 0); got != "export  0" {
		t.Fatal(got)
	}
	total := int64(20)
	current = 5
	s.Stage, s.Total = "Epoch 4/10", &total
	percent := 25.0
	if got := stageText(s, &percent, 6); got != "Epoch 4/10  25% (5/20)  ETA 6s" {
		t.Fatal(got)
	}
	current, total, percent = 99999, 100000, 99.999
	if got := stageText(s, &percent, 0); got != "Epoch 4/10  99.9% (99999/100000)" {
		t.Fatal(got)
	}
}
