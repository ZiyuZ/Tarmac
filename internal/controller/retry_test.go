package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/notify"
	"github.com/ZiyuZ/Tarmac/internal/store"
	"github.com/ZiyuZ/Tarmac/internal/transport"
)

func TestFailedEditRetryAndFinalNotification(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	c := New(Config{DataDir: dir}, st, nil, nil, nil)
	defer c.notify.Close()
	api := httptest.NewServer(c.Handler())
	defer api.Close()
	// No scheduler. Advance the two executions individually and observe the
	// notification log at the exact point each result has been committed.
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/hook":
			w.WriteHeader(http.StatusNoContent)
		case "/metrics/second", "/metrics/third":
			w.Write([]byte("[]"))
		default:
			w.Write([]byte(`{"eof":true,"entries":[]}`))
		}
	}))
	defer worker.Close()
	wc := transport.NewHTTPWorkerClient(worker.URL, "token", nil)
	if err := st.UpsertNotifier(ctx, &model.Notifier{Name: "hook", Enabled: true, Kind: model.NotifierKindWebhook, Config: model.NotifierConfig{URL: worker.URL + "/hook"}}); err != nil {
		t.Fatal(err)
	}
	batch := &model.Batch{ID: "b", NotifyOn: model.NotifyFailureOnly, NotifierRef: "hook:agent", NotifyDebounceSec: 12, OnFailure: model.OnFailureStopBatch}
	if err := st.CreateBatch(ctx, batch); err != nil {
		t.Fatal(err)
	}
	first := &model.Job{ID: "j", Name: "train", BatchID: batch.ID, Attempt: 1, ExecutionID: "first", AssignedNode: "old", Status: model.JobStatusFailed, ExitCode: new(23), Command: []string{"old"}, Env: map[string]string{"OLD": "1"}, GPUs: 2}
	if err := st.CreateJob(ctx, first); err != nil {
		t.Fatal(err)
	}
	url := api.URL + "/api/jobs/j"
	patch := map[string]any{"expected_revision": 1, "expected_attempt": 1, "command": []string{"new"}, "env": map[string]string{"B": "2"}, "node": "local", "gpus": 0, "min_disk_gb": 10, "max_retries": 1}
	if code, data := doJSONReq(t, "PATCH", url, patch); code != 200 {
		t.Fatal(code, string(data))
	}
	edited, err := st.GetJob(ctx, "j")
	if err != nil || edited.Status != model.JobStatusFailed || edited.ExecutionID != "first" || edited.ConfigRevision != 2 || edited.MaxRetries != 1 ||
		edited.ExitCode == nil || *edited.ExitCode != 23 {
		t.Fatalf("edit %+v %v", edited, err)
	}
	if code, data := doJSONReq(t, "POST", url+"/retry", nil); code != 200 {
		t.Fatal(code, string(data))
	}
	stale := map[string]any{"expected_status": "failed", "expected_revision": 2, "expected_attempt": 1, "max_retries": 0}
	if code, data := doJSONReq(t, "PATCH", url, stale); code != http.StatusConflict {
		t.Fatalf("stale draft applied after retry: %d %s", code, data)
	}
	for i, id := range []string{"second", "third"} {
		job, err := st.GetJob(ctx, "j")
		if err != nil || job.Status != model.JobStatusQueued || job.ExecutionID != "" || job.Attempt != i+1 || job.RetryBase != 1 ||
			job.BatchID != "b" || job.Command[0] != "new" || job.Env["B"] != "2" || job.GPUs != 0 || job.MinDiskGB != 10 || job.NodeReq != "local" {
			t.Fatalf("retry %+v %v", job, err)
		}
		job.Attempt++
		job.Status, job.AssignedNode, job.ExecutionID = model.JobStatusRunning, "local", id
		if err := st.UpdateJob(ctx, job); err != nil {
			t.Fatal(err)
		}
		result := model.WorkerExecSummary{JobID: job.ID, ExecutionID: id, ExitCode: new(4), StartedAt: model.NowUnix() - 5, FinishedAt: model.NowUnix()}
		c.reconcileCompletedExec(ctx, wc, result, 0)
		c.reconcileCompletedExec(ctx, wc, result, 0) // replay after lost ACK
		logs, err := st.ListNotificationLogs(ctx, store.NotificationFilter{})
		if err != nil || len(logs) != i {
			t.Fatalf("attempt %d: %+v %v", job.Attempt, logs, err)
		}
		if i == 1 {
			var payload notify.Payload
			if logs[0].Status != "sent" || json.Unmarshal([]byte(logs[0].Payload), &payload) != nil ||
				payload.Target != "agent" || payload.FailedCount != 1 || len(payload.Jobs) != 1 || payload.Jobs[0].Attempt != 3 {
				t.Fatal(logs[0])
			}
		}
	}
	b, err := st.GetBatch(ctx, "b")
	if err != nil || b.NotifierRef != batch.NotifierRef || b.NotifyOn != batch.NotifyOn || b.NotifyDebounceSec != batch.NotifyDebounceSec || b.OnFailure != batch.OnFailure {
		t.Fatal(b, err)
	}
	history, err := st.ListJobRevisions(ctx, "j")
	if err != nil || len(history) != 2 || !history[1].Config.Equal(first.Config()) ||
		!slices.Equal(history[1].Attempts, []int{1}) || !slices.Equal(history[0].Attempts, []int{2, 3}) || !history[0].Config.Equal(edited.Config()) {
		t.Fatalf("history %+v %v", history, err)
	}
}
