package notify

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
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
			if _, err := st.SubmitJobs(ctx, batch, []*model.Job{job}); err != nil {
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
		switch p.EventType {
		case "job_done":
			if r.URL.Path != "/paseo" || p.Target != "old" {
				t.Errorf("unexpected job receiver: %s %s", r.URL.Path, p.Target)
			}
			// Change the route before the first delivery returns.
			if _, err := st.SetBatchNotifier(ctx, p.BatchID, "orca:new", nil); err != nil {
				t.Error(err)
			}
		case "batch_summary":
			if r.URL.Path != "/orca" || p.Target != "new" {
				t.Errorf("unexpected summary receiver: %s %s", r.URL.Path, p.Target)
			}
		default:
			t.Errorf("unexpected notification %s", p.EventType)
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
	if _, err := st.SubmitJobs(ctx, batch, []*model.Job{job}); err != nil {
		t.Fatal(err)
	}
	e := NewEngine(st, srv.Client())
	defer e.Close()
	e.OnJobTerminal(ctx, job)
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
