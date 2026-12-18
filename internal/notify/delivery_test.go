package notify

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func TestDeliveryRechecksNotifierAfterSubmission(t *testing.T) {
	for _, tc := range []struct {
		change, ref, wantErr string
	}{
		{"deleted", "hook:agent-a", "not found"},
		{"disabled", "hook:agent-a", "disabled"},
		{"target-required", "hook", "requires a target"},
	} {
		t.Run(tc.change, func(t *testing.T) {
			st := openNotifyTestStore(t)
			ctx := t.Context()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				t.Error("invalid route reached the receiver")
			}))
			defer srv.Close()
			e := NewEngine(st, srv.Client())
			defer e.Close()
			n := &model.Notifier{
				Name: "hook", Kind: model.NotifierKindWebhook, Enabled: true,
				Config: model.NotifierConfig{URL: srv.URL},
			}
			if err := st.UpsertNotifier(ctx, n); err != nil {
				t.Fatal(err)
			}
			batch := &model.Batch{ID: "run", NotifyOn: model.NotifyFailureOnly, NotifierRef: tc.ref}
			job := &model.Job{ID: "j1", BatchID: batch.ID, Name: "train", Command: []string{"false"}}
			if _, err := st.SubmitJobs(ctx, batch, []store.JobSubmission{{Job: job}}); err != nil {
				t.Fatal(err)
			}
			if tc.change == "deleted" {
				if err := st.DeleteNotifier(ctx, n.Name); err != nil {
					t.Fatal(err)
				}
			} else {
				n.Enabled = tc.change != "disabled"
				n.Config.RequireTarget = tc.change == "target-required"
				if err := st.UpsertNotifier(ctx, n); err != nil {
					t.Fatal(err)
				}
			}

			job.Status = model.JobStatusFailed
			job.FinishedAt = model.NowUnix()
			if err := st.UpdateJob(ctx, job); err != nil {
				t.Fatal(err)
			}
			e.OnJobTerminal(ctx, job)
			logs, err := st.ListNotificationLogs(ctx, store.NotificationFilter{BatchID: batch.ID, Limit: 10})
			if err != nil || len(logs) != 1 {
				t.Fatalf("expected one failed delivery, got %v, %v", logs, err)
			}
			got := logs[0]
			if got.NotifierName != n.Name || got.JobID != job.ID || got.EventType != "job_done" ||
				got.Status != "failed" || !strings.Contains(got.Error, tc.wantErr) || strings.Contains(got.Error, "agent-a") {
				t.Fatalf("unexpected notification log: %+v", got)
			}
			var body Payload
			if err := json.Unmarshal([]byte(got.Payload), &body); err != nil || body.FailedCount != 1 || len(body.Jobs) != 1 {
				t.Fatalf("invalid payload: %s, %v", got.Payload, err)
			}
		})
	}
}

func TestRecipientChangesDuringJobDelivery(t *testing.T) {
	st, ctx := openNotifyTestStore(t), t.Context()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p Payload
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			t.Error(err)
			return
		}
		if p.EventType != "job_done" || len(p.Jobs) != 1 {
			t.Errorf("unexpected notification %+v", p)
			return
		}
		switch p.Jobs[0].ID {
		case "j":
			if r.URL.Path != "/paseo" || p.Target != "old" || p.BatchComplete {
				t.Errorf("unexpected first delivery: %+v", p)
			}
			// Only future executions should reach the new recipient.
			if _, _, err := st.EditBatch(ctx, p.BatchID, store.BatchEdit{BatchFields: store.BatchFields{NotifierRef: new("orca:new")}}); err != nil {
				t.Error(err)
			}
		case "other":
			if r.URL.Path != "/orca" || p.Target != "new" || !p.BatchComplete {
				t.Errorf("unexpected last delivery: %+v", p)
			}
		default:
			t.Errorf("unexpected job %s", p.Jobs[0].ID)
		}
	}))
	defer srv.Close()
	for _, name := range []string{"orca", "paseo"} {
		if err := st.UpsertNotifier(ctx, &model.Notifier{Name: name, Kind: model.NotifierKindWebhook,
			Config: model.NotifierConfig{URL: srv.URL + "/" + name, RequireTarget: true}, Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	batch := &model.Batch{ID: "exp", NotifyOn: model.NotifyEveryJob, NotifierRef: "paseo:old"}
	job := &model.Job{ID: "j", BatchID: batch.ID, Name: "train", Command: []string{"true"}, Status: model.JobStatusSucceeded}
	other := &model.Job{ID: "other", Name: "other", BatchID: batch.ID, Command: []string{"true"}, Status: model.JobStatusRunning}
	if _, err := st.SubmitJobs(ctx, batch, []store.JobSubmission{{Job: job}, {Job: other}}); err != nil {
		t.Fatal(err)
	}
	e := NewEngine(st, srv.Client())
	defer e.Close()
	e.OnJobTerminal(ctx, job)
	e.OnJobTerminal(ctx, job)
	other.Status = model.JobStatusSucceeded
	if err := st.UpdateJob(ctx, other); err != nil {
		t.Fatal(err)
	}
	e.OnJobTerminal(ctx, other)
	logs, err := st.ListNotificationLogs(ctx, store.NotificationFilter{BatchID: batch.ID})
	if err != nil || len(logs) != 2 || logs[0].NotifierName != "orca" || logs[1].NotifierName != "paseo" ||
		logs[0].Status != "sent" || logs[1].Status != "sent" {
		t.Fatalf("unexpected delivery receipts: %+v %v", logs, err)
	}
}

func TestSendTestCanProbeWithoutTargetAndLogsBothOutcomes(t *testing.T) {
	st := openNotifyTestStore(t)
	ctx := t.Context()
	e := NewEngine(st, nil)
	defer e.Close()
	n := &model.Notifier{
		Name: "probe", Kind: model.NotifierKindCommand, Enabled: true,
		Config: model.NotifierConfig{
			RequireTarget:   true,
			CommandTemplate: `test "$TARMAC_NOTIFY_EVENT" = test && test -z "$TARMAC_NOTIFY_TARGET" && command -v printf >/dev/null`,
		},
	}
	if err := st.UpsertNotifier(ctx, n); err != nil {
		t.Fatal(err)
	}
	if err := e.SendTest(ctx, n.Name); err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := e.SendTest(cancelled, n.Name); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	logs, err := st.ListNotificationLogs(ctx, store.NotificationFilter{BatchID: "test", Limit: 10})
	if err != nil || len(logs) != 2 {
		t.Fatalf("expected 2 test deliveries, got %v, %v", logs, err)
	}
	if logs[0].Status != "failed" || logs[0].Error == "" || logs[1].Status != "sent" || logs[1].EventType != "test" || logs[1].JobID != "" {
		t.Fatalf("unexpected notification logs: %+v, %+v", logs[0], logs[1])
	}
}

func TestEveryJobConcurrentCallbacksAndManualRetry(t *testing.T) {
	ctx, st := t.Context(), openNotifyTestStore(t)
	var mu sync.Mutex
	var received []Payload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p Payload
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			t.Error(err)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		received = append(received, p)
	}))
	defer srv.Close()
	if err := st.UpsertNotifier(ctx, &model.Notifier{Name: "hook", Kind: model.NotifierKindWebhook, Enabled: true, Config: model.NotifierConfig{URL: srv.URL}}); err != nil {
		t.Fatal(err)
	}
	batch := &model.Batch{ID: "parallel", NotifyOn: model.NotifyEveryJob, NotifierRef: "hook"}
	first := &model.Job{ID: "first", Name: "first", BatchID: batch.ID, Command: []string{"false"}, Attempt: 1, ExecutionID: "initial", Status: model.JobStatusFailed}
	other := &model.Job{ID: "other", Name: "other", BatchID: batch.ID, Command: []string{"true"}, Attempt: 1, ExecutionID: "second", Status: model.JobStatusSucceeded}
	if _, err := st.SubmitJobs(ctx, batch, []store.JobSubmission{{Job: first}, {Job: other}}); err != nil {
		t.Fatal(err)
	}
	engine := NewEngine(st, srv.Client())
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() { engine.OnJobTerminal(ctx, first) })
		wg.Go(func() { engine.OnJobTerminal(ctx, other) })
	}
	wg.Wait()
	engine.Close()

	next := NewEngine(st, srv.Client())
	defer next.Close()
	next.OnJobTerminal(ctx, first)
	next.OnJobTerminal(ctx, other)
	retried, _, err := st.RetryJob(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	retried.Status, retried.Attempt, retried.ExecutionID = model.JobStatusSucceeded, 2, "repaired"
	if err := st.UpdateJob(ctx, retried); err != nil {
		t.Fatal(err)
	}
	next.OnJobTerminal(ctx, first) // Late callback for the previous execution.
	next.OnJobTerminal(ctx, retried)
	next.OnJobTerminal(ctx, retried)
	mu.Lock()
	defer mu.Unlock()
	if len(received) != 3 {
		t.Fatalf("expected two job events plus a retry: %+v", received)
	}
	for i, p := range received {
		if p.EventType != "job_done" || len(p.Jobs) != 1 || p.BatchComplete != (i > 0) || strings.Contains(p.Message, "Batch parallel complete") != p.BatchComplete {
			t.Fatalf("unexpected delivery %d: %+v", i, p)
		}
	}
	if received[0].Jobs[0].ID == received[1].Jobs[0].ID || received[2].Jobs[0].ExecutionID != "repaired" || !strings.Contains(received[2].Message, "attempt 2") {
		t.Fatalf("wrong executions: %+v", received)
	}
}
