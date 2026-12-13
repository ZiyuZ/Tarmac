package store

import (
	"math"
	"slices"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestQueueMoveRollbackAndReopen(t *testing.T) {
	ctx := t.Context()
	path := t.TempDir() + "/queue.db"
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, batch := range []string{"a", "b"} {
		if err := s.CreateBatch(ctx, &model.Batch{ID: batch}); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"1", "2"} {
			if err := s.CreateJob(ctx, &model.Job{ID: batch + name, BatchID: batch, Name: name, Command: []string{"true"}, CreatedAt: 1}); err != nil {
				t.Fatal(err)
			}
		}
	}
	check := func(db *Store, want ...string) {
		t.Helper()
		jobs, err := db.ListJobs(ctx, JobFilter{})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, job := range jobs {
			got = append(got, job.ID)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("got %v want %v", got, want)
		}
	}
	move := QueueMove{BatchID: "b", Action: "front"}
	if _, err := s.db.Exec(`CREATE TRIGGER fail_second BEFORE UPDATE OF priority ON jobs WHEN NEW.id='b2'
		BEGIN SELECT RAISE(ABORT,'injected failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ReorderQueue(ctx, move); err == nil {
		t.Fatal("expected second update to fail")
	}
	check(s, "a1", "a2", "b1", "b2")
	if _, err := s.db.Exec("DROP TRIGGER fail_second"); err != nil {
		t.Fatal(err)
	}
	result, err := s.ReorderQueue(ctx, move)
	if err != nil || len(result.Changes) != 2 {
		t.Fatalf("move: %+v %v", result, err)
	}
	if again, err := s.ReorderQueue(ctx, move); err != nil || len(again.Changes) != 0 {
		t.Fatalf("repeated move changed queue: %+v %v", again, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	check(reopened, "b1", "b2", "a1", "a2")
}

func TestQueuePriorityLimits(t *testing.T) {
	for _, tc := range []struct {
		action   string
		priority int
	}{
		{"front", math.MaxInt}, {"back", math.MinInt},
	} {
		a, b := queueItem{id: "a", priority: tc.priority}, queueItem{id: "b", priority: tc.priority}
		ranks := (QueueMove{Action: tc.action}).priorities([]queueItem{a, b}, []queueItem{b, a})
		if ranks[0] <= ranks[1] {
			t.Fatalf("%s overflowed: %v", tc.action, ranks)
		}
	}
}
