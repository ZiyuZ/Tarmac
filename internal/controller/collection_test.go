package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/transport"
)

func TestFinalReportFetchRetriesBeforeAck(t *testing.T) {
	env := setupTestController(t)
	ctx := t.Context()
	if err := env.store.CreateBatch(ctx, &model.Batch{ID: "batch"}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"train", "empty"} {
		job := &model.Job{ID: id, Name: id, BatchID: "batch", Command: []string{"true"},
			Status: model.JobStatusRunning, ExecutionID: id, Attempt: 1}
		if err := env.store.CreateJob(ctx, job); err != nil {
			t.Fatal(err)
		}
	}
	var gets, acks, emptyACK atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/metrics/train":
			if gets.Add(1) == 1 {
				http.Error(w, "transient result read error", http.StatusServiceUnavailable)
				return
			}
			fmt.Fprint(w, `[{"timestamp":120,"phase":"summary","metrics":{"accuracy":0.92}}]`)
		case "/metrics/empty":
			fmt.Fprint(w, `[]`)
		case "/ack/train":
			if acks.Add(1) == 1 {
				http.Error(w, "lost ACK", http.StatusServiceUnavailable)
			}
		case "/ack/empty":
			emptyACK.Add(1)
		case "/logs/train", "/logs/empty":
			fmt.Fprint(w, `{"eof":true}`)
		default:
			fmt.Fprint(w, `{"entries":[]}`)
		}
	}))
	defer server.Close()
	wc := transport.NewHTTPWorkerClient(server.URL, "token", nil)
	exit := 0
	finish := func(id string, status model.JobStatus) {
		t.Helper()
		env.ctrl.reconcileCompletedExec(ctx, wc, model.WorkerExecSummary{
			ExecutionID: id, JobID: id, ExitCode: &exit, StartedAt: 23, FinishedAt: 123,
		}, 27572)
		job, err := env.store.GetJob(ctx, id)
		if err != nil || job.Status != status || job.Attempt != 1 ||
			job.ExitCode == nil || *job.ExitCode != 0 || job.FinishedAt != 27695 || job.StartedAt != 27595 {
			t.Fatalf("expected %s %s after process exit, got %+v, %v", id, status, job, err)
		}
	}

	finish("train", model.JobStatusCollecting)
	if gets.Load() != 1 || acks.Load() != 0 {
		t.Fatalf("expected one failed pull and no ACK, got pulls=%d ACKs=%d", gets.Load(), acks.Load())
	}
	// Another execution can complete in this poll even with an empty final report.
	finish("empty", model.JobStatusSucceeded)
	if emptyACK.Load() != 1 {
		t.Fatal("an empty metrics response should allow completion")
	}
	finish("train", model.JobStatusSucceeded)
	if acks.Load() != 1 {
		t.Fatal("expected ACK after successful replay")
	}
	// A lost ACK must not replay a completed execution or send another notification.
	finish("train", model.JobStatusSucceeded)
	rows, err := env.store.ListJobMetrics(ctx, "train", 0)
	if gets.Load() != 2 || acks.Load() != 2 || err != nil || len(rows) != 1 ||
		rows[0].CreatedAt != 27692 || rows[0].Phase != "summary" || rows[0].Metrics["accuracy"] != 0.92 {
		t.Fatalf("pulls=%d ACKs=%d reports=%+v error=%v", gets.Load(), acks.Load(), rows, err)
	}
}

func TestLostCollectionNeverRetriesTraining(t *testing.T) {
	env := setupTestController(t)
	ctx := t.Context()
	if err := env.store.CreateBatch(ctx, &model.Batch{ID: "b"}); err != nil {
		t.Fatal(err)
	}
	exit := 0
	for _, status := range []model.JobStatus{model.JobStatusCollecting, model.JobStatusSucceeded} {
		job := &model.Job{ID: string(status), Name: string(status), BatchID: "b", Command: []string{"true"},
			Status: status, AssignedNode: "worker", ExecutionID: string(status), Attempt: 1,
			MaxRetries: 3, ExitCode: &exit, FinishedAt: 123}
		if err := env.store.CreateJob(ctx, job); err != nil {
			t.Fatal(err)
		}
	}
	env.ctrl.reconcileOrphanedJobs(ctx, "worker", map[string]struct{}{"collecting": {}})
	waiting, err := env.store.GetJob(ctx, "collecting")
	if err != nil || waiting.Status != model.JobStatusCollecting {
		t.Fatalf("expected collection to continue while execution exists, got %+v, %v", waiting, err)
	}
	env.ctrl.reconcileOrphanedJobs(ctx, "worker", nil)
	lost, err := env.store.GetJob(ctx, "collecting")
	if err != nil || lost.Status != model.JobStatusFailed || lost.Attempt != 1 || lost.ExitCode == nil ||
		*lost.ExitCode != 0 || lost.FinishedAt != 123 || lost.FailureReason == "" {
		t.Fatalf("expected a lost result without a retry, got %+v, %v", lost, err)
	}
	saved, err := env.store.GetJob(ctx, "succeeded")
	if err != nil || saved.Status != model.JobStatusSucceeded || saved.FailureReason != "" {
		t.Fatalf("previously collected result changed: %+v, %v", saved, err)
	}
}

func TestFinalLogPublishedOnlyAfterEOF(t *testing.T) {
	c := &Controller{cfg: Config{DataDir: t.TempDir()}}
	job := &model.Job{ID: "train"}
	path := c.logPath(job.ID)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("previous"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"interrupted", "stalled", "complete"} {
		t.Run(mode, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("offset") != "5" {
					fmt.Fprint(w, `{"data":"first","next_offset":5}`)
					return
				}
				switch mode {
				case "interrupted":
					http.Error(w, "read failed", 500)
				case "stalled":
					fmt.Fprint(w, `{"next_offset":5}`)
				default:
					fmt.Fprint(w, `{"data":"last","next_offset":9,"eof":true}`)
				}
			}))
			defer srv.Close()
			err := c.collectFinalLog(t.Context(), transport.NewHTTPWorkerClient(srv.URL, "token", nil), job, "exec")
			want := "previous"
			if mode == "complete" {
				want = "firstlast"
			}
			if (err == nil) != (mode == "complete") {
				t.Fatalf("unexpected result: %v", err)
			}
			got, err := os.ReadFile(path)
			if err != nil || string(got) != want {
				t.Fatalf("archive=%q, want %q, err=%v", got, want, err)
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 1 {
				t.Fatalf("temporary files remain: %v, %v", entries, err)
			}
		})
	}
}
