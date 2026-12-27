package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func newTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "tarmac.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestWebhookDeliveryAndSmartSummaryNoDuplicates(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()

	var mu sync.Mutex
	var got []Payload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p Payload
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		mu.Lock()
		got = append(got, p)
		mu.Unlock()
		w.WriteHeader(200)
	}))
	defer srv.Close()

	if err := st.UpsertNotifier(ctx, &model.Notifier{
		Name:    "hook",
		Kind:    model.NotifierKindWebhook,
		Config:  model.NotifierConfig{URL: srv.URL},
		Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}

	batch := &model.Batch{
		ID:                "b1",
		OnFailure:         model.OnFailureContinue,
		NotifyOn:          model.NotifySmart,
		NotifierRef:       "hook:room-1",
		NotifyDebounceSec: 1,
	}
	if err := st.CreateBatch(ctx, batch); err != nil {
		t.Fatal(err)
	}
	now := model.NowUnix()
	j1 := &model.Job{ID: "j1", BatchID: "b1", Name: "run1", Command: []string{"echo"}, Status: model.JobStatusSucceeded, Attempt: 1, ExecutionID: "e1", FinishedAt: now}
	j2 := &model.Job{ID: "j2", BatchID: "b1", Name: "run2", Command: []string{"echo"}, Status: model.JobStatusRunning, Attempt: 1, ExecutionID: "e2"}
	if err := st.CreateJob(ctx, j1); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateJob(ctx, j2); err != nil {
		t.Fatal(err)
	}

	eng := NewEngine(st, srv.Client())
	defer eng.Close()

	// j1 succeeds while j2 still running -> no notification yet.
	eng.OnJobTerminal(ctx, j1)
	eng.processDue(ctx)
	mu.Lock()
	if len(got) != 0 {
		t.Fatalf("expected 0 payloads while batch incomplete, got %d", len(got))
	}
	mu.Unlock()

	// j2 finishes -> single batch_summary containing both jobs.
	j2.Status = model.JobStatusSucceeded
	j2.FinishedAt = now
	if err := st.UpdateJob(ctx, j2); err != nil {
		t.Fatal(err)
	}
	eng.OnJobTerminal(ctx, j2)

	// Calling again must not duplicate because receipts are persisted.
	eng.OnJobTerminal(ctx, j2)
	eng.processDue(ctx)

	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || got[0].EventType != "batch_summary" || got[0].SucceededCount != 2 || got[0].Target != "room-1" {
		t.Fatalf("unexpected payloads: %+v", got)
	}
}

func TestWebhookRetryBackoffAndPermanentFailure(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()

	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bad" {
			w.WriteHeader(400)
			return
		}
		if calls.Add(1) == 1 {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(200)
	}))
	defer srv.Close()

	if err := st.UpsertNotifier(ctx, &model.Notifier{
		Name: "flaky", Kind: model.NotifierKindWebhook,
		Config: model.NotifierConfig{URL: srv.URL}, Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertNotifier(ctx, &model.Notifier{
		Name: "bad400", Kind: model.NotifierKindWebhook,
		Config: model.NotifierConfig{URL: srv.URL + "/bad"}, Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}

	eng := NewEngine(st, srv.Client())
	defer eng.Close()

	// Transient 503 enters pending, then succeeds on processDue once due.
	if err := st.CreateBatch(ctx, &model.Batch{ID: "b1", NotifierRef: "flaky"}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateJob(ctx, &model.Job{ID: "j1", BatchID: "b1", Name: "j1", Command: []string{"true"}, Status: model.JobStatusSucceeded, Attempt: 1, ExecutionID: "e1"}); err != nil {
		t.Fatal(err)
	}
	now := model.NowUnix()
	_ = eng.record(ctx, "flaky", model.NotifySmart, Payload{
		EventType: "job_done", BatchID: "b1", Timestamp: now,
		Jobs: []JobSummary{{ID: "j1", Status: model.JobStatusSucceeded, Attempt: 1, ExecutionID: "e1"}},
	})
	eng.processDue(ctx)
	logs, err := st.ListNotificationLogs(ctx, store.NotificationFilter{Limit: 10})
	if err != nil || len(logs) != 1 || logs[0].Status != "pending" || logs[0].Attempts != 1 {
		t.Fatalf("expected pending retry log, got %+v err=%v", logs, err)
	}

	// Make it immediately due and process.
	if err := st.UpdateNotificationDelivery(ctx, logs[0].ID, "pending", 1, now-1, "503"); err != nil {
		t.Fatal(err)
	}
	eng.processDue(ctx)

	logs, err = st.ListNotificationLogs(ctx, store.NotificationFilter{Limit: 10})
	if err != nil || logs[0].Status != "sent" || logs[0].Attempts != 2 {
		t.Fatalf("expected sent after retry, got %+v err=%v", logs, err)
	}

	route := "bad400"
	if _, _, err := st.EditBatch(ctx, "b1", store.BatchEdit{BatchFields: store.BatchFields{NotifierRef: &route}}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"flaky", route} {
		if err := eng.record(ctx, name, model.NotifySmart, Payload{EventType: "job_done", BatchID: "b1", Timestamp: now}); err != nil {
			t.Fatal(err)
		}
	}
	eng.processDue(ctx)
	logs, err = st.ListNotificationLogs(ctx, store.NotificationFilter{Limit: 2})
	if err != nil || len(logs) != 2 || logs[0].Status != "failed" || logs[1].Status != "skipped" || calls.Load() != 2 {
		t.Fatalf("expected permanent failure and stale route skipped: %+v err=%v", logs, err)
	}
}

func TestTTLExpirationAndSecretRedaction(t *testing.T) {
	st := newTestStore(t)
	ctx := context.Background()

	if err := st.UpsertNotifier(ctx, &model.Notifier{
		Name: "secret", Kind: model.NotifierKindWebhook,
		Config: model.NotifierConfig{URL: "http://127.0.0.1:1/hook?token=supersecret"}, Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}

	eng := NewEngine(st, &http.Client{Timeout: time.Second})
	defer eng.Close()

	// Secret URL must not leak into error strings.
	err := eng.SendTest(ctx, "secret")
	if err == nil || strings.Contains(err.Error(), "supersecret") {
		t.Fatalf("expected redacted error without token, got: %v", err)
	}

	// Expired payload is logged as expired without attempting delivery.
	if err := st.CreateBatch(ctx, &model.Batch{ID: "b-old"}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateJob(ctx, &model.Job{ID: "j-old", BatchID: "b-old", Name: "j-old", Command: []string{"true"}, Status: model.JobStatusSucceeded, Attempt: 1}); err != nil {
		t.Fatal(err)
	}
	eng.SetTTLMinutes(1)
	_ = eng.record(ctx, "secret", model.NotifySmart, Payload{
		EventType: "job_done", BatchID: "b-old", Timestamp: model.NowUnix() - 120,
		Jobs: []JobSummary{{ID: "j-old", Status: model.JobStatusSucceeded, Attempt: 1}},
	})
	logs, err := st.ListNotificationLogs(ctx, store.NotificationFilter{Limit: 10})
	if err != nil || len(logs) == 0 || logs[0].Status != "expired" {
		t.Fatalf("expected expired status, got %+v err=%v", logs, err)
	}
}
