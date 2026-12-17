package store

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestCompactStatus(t *testing.T) {
	s := openTestStore(t)
	ctx := t.Context()
	for _, id := range []string{"b", "archive"} {
		if err := s.CreateBatch(ctx, &model.Batch{ID: id, Archived: id == "archive", NotifierRef: "secret"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"queued", "running", "syncing", "collecting", "failed", "succeeded", "blocked", "cancelled", "old"} {
		j := &model.Job{ID: id, BatchID: "b", Name: id, Status: model.JobStatus(id), Command: []string{"secret"}, Env: map[string]string{"TOKEN": "secret"}, SyncSummary: &model.SyncSummary{Uploaded: []string{"secret"}}}
		if id == "old" {
			j.Status = model.JobStatusSucceeded
			j.BatchID = "archive"
		}
		if id == "running" {
			j.AssignedNode = "w"
			j.ExecutionID = "exec"
			j.Progress = &model.JobProgress{StageProgress: model.StageProgress{Stage: "train", Current: new(int64(0)), Total: new(int64(8))}, StageIndex: 2, Percent: new(0.0)}
		}
		if id == "queued" {
			j.Priority = 99
		}
		if err := s.CreateJob(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	snap, err := s.Status(ctx, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Batches) != 1 || len(snap.Batches[0].Counts) != 8 || snap.Batches[0].Counts["queued"] != 1 || snap.Batches[0].Counts["succeeded"] != 1 || len(snap.Jobs) != 3 {
		t.Fatalf("%+v", snap)
	}
	for _, j := range snap.Jobs {
		if j.Status.IsTerminal() || j.Status == "queued" {
			t.Fatal(j)
		}
	}
	raw, err := json.Marshal(snap)
	if err != nil || strings.Contains(string(raw), "secret") || !strings.Contains(string(raw), `"percent":0`) || !strings.Contains(string(raw), `"stage_index":2`) || !strings.Contains(string(raw), `"current":0`) {
		t.Fatalf("%s %v", raw, err)
	}
	all, err := s.Status(ctx, "", "", true)
	if err != nil || len(all.Jobs) != 8 || all.Jobs[0].ID != "queued" {
		t.Fatalf("%+v %v", all, err)
	}
	b, err := s.Status(ctx, "archive", "", false)
	if err != nil || len(b.Jobs) != 1 || !b.Batches[0].Archived || b.Jobs[0].ID != "old" || b.Nodes != nil {
		t.Fatalf("%+v %v", b, err)
	}
	one, err := s.Status(ctx, "", "old", false)
	if err != nil || len(one.Jobs) != 1 || one.Jobs[0].Status != "succeeded" || one.Nodes != nil || one.Batches != nil {
		t.Fatalf("%+v %v", one, err)
	}
	for _, ids := range [][2]string{{"unknown", ""}, {"", "unknown"}} {
		if _, err := s.Status(ctx, ids[0], ids[1], false); !errors.Is(err, model.ErrNotFound) {
			t.Fatalf("%v: %v", ids, err)
		}
	}
}

func TestReadProgressWithoutStagePreservesOnlyActivity(t *testing.T) {
	p := readProgress(`{"label":"old","percent":99,"advanced_at":10,"updated_at":20}`, model.JobStatusSucceeded)
	if p == nil || *p != (model.JobProgress{UpdatedAt: 20}) {
		t.Fatalf("unexpected historical stage: %+v", p)
	}
}
