package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func terminalJob(t *testing.T, ctx context.Context, e *Engine, id, ref string, policy model.NotifyPolicy, age int64) *model.Job {
	t.Helper()
	b := &model.Batch{ID: id, NotifierRef: ref, NotifyOn: policy}
	j := &model.Job{ID: "job-" + id, Name: "sample", BatchID: id, Command: []string{"true"}, Status: model.JobStatusSucceeded, Attempt: 1, ExecutionID: "exec-" + id, FinishedAt: model.NowUnix() - age}
	if _, err := e.store.SubmitJobs(t.Context(), b, []store.JobSubmission{{Job: j}}); err != nil {
		t.Fatal(err)
	}
	e.OnJobTerminal(ctx, j)
	return j
}

func TestPendingDeliveryGroupsByRecipientAcrossRestart(t *testing.T) {
	ctx, st := t.Context(), openNotifyTestStore(t)
	var online atomic.Bool
	var attempts atomic.Int32
	received := make(chan Payload, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		if !online.Load() {
			w.WriteHeader(503)
			return
		}
		var p Payload
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			t.Error(err)
		}
		received <- p
	}))
	defer srv.Close()
	for _, name := range []string{"a", "b"} {
		if err := st.UpsertNotifier(ctx, &model.Notifier{Name: name, Kind: model.NotifierKindWebhook, Enabled: true, Config: model.NotifierConfig{URL: srv.URL}}); err != nil {
			t.Fatal(err)
		}
	}
	e := NewEngine(st, srv.Client())
	j := terminalJob(t, ctx, e, "first", "a:chat", model.NotifyEveryJob, 0)
	terminalJob(t, ctx, e, "second", "a:chat", model.NotifyBatchOnly, 0)
	terminalJob(t, ctx, e, "third", "a:other", model.NotifyBatchOnly, 0)
	terminalJob(t, ctx, e, "fourth", "b:chat", model.NotifyBatchOnly, 0)
	if attempts.Load() != 3 {
		t.Fatalf("got %d initial deliveries", attempts.Load())
	}
	if err := e.retryPending(ctx); err != nil {
		t.Fatal(err)
	}
	if attempts.Load() != 6 {
		t.Fatal("expected one retry per route")
	}
	e.Close()
	next := NewEngine(st, srv.Client())
	defer next.Close()
	// A replayed completion cannot create a second pending receipt.
	next.OnJobTerminal(ctx, j)
	online.Store(true)
	for range 2 {
		if err := next.retryPending(ctx); err != nil {
			t.Fatal(err)
		}
	}
	next.OnJobTerminal(ctx, &model.Job{ID: "job-second", BatchID: "second", Status: model.JobStatusSucceeded})
	if len(received) != 3 {
		t.Fatalf("got %d deliveries", len(received))
	}
	var merged bool
	for range 3 {
		p := <-received
		if p.EventType == "digest" {
			if merged || p.Target != "chat" || p.BatchID != "" || p.SucceededCount != 2 || len(p.Jobs) != 2 || p.Jobs[0].ID != j.ID || p.Jobs[1].BatchID != "second" ||
				!strings.Contains(p.Message, "first:") || !strings.Contains(p.Message, "second:") {
				t.Fatalf("bad digest %+v", p)
			}
			merged = true
		} else if p.EventType != "batch_summary" || !((p.BatchID == "third" && p.Target == "other") || (p.BatchID == "fourth" && p.Target == "chat")) {
			t.Fatalf("mixed routes %+v", p)
		}
	}
	if !merged {
		t.Fatal("missing digest")
	}
	logs, err := st.ListNotificationLogs(ctx, store.NotificationFilter{})
	if err != nil || len(logs) != 4 {
		t.Fatalf("receipts %+v %v", logs, err)
	}
	for _, l := range logs {
		if l.Status != "sent" || l.Error != "" {
			t.Fatalf("unexpected receipt %+v", l)
		}
	}
}

func TestRecoveryDropsStaleNotifications(t *testing.T) {
	ctx, st := t.Context(), openNotifyTestStore(t)
	received := make(chan Payload, 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p Payload
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			t.Error(err)
		}
		received <- p
	}))
	defer srv.Close()
	if err := st.UpsertNotifier(ctx, &model.Notifier{Name: "hook", Kind: model.NotifierKindWebhook, Enabled: true, Config: model.NotifierConfig{URL: srv.URL}}); err != nil {
		t.Fatal(err)
	}
	e := NewEngine(st, srv.Client())
	defer e.Close()
	ctx = FromReconnectedWorker(ctx)
	for _, id := range []string{"keep", "rerun", "moved", "also-keep"} {
		terminalJob(t, ctx, e, id, "hook:agent", model.NotifyBatchOnly, 2)
	}
	old := terminalJob(t, ctx, e, "old", "hook:agent", model.NotifyBatchOnly, 70)
	terminalJob(t, ctx, e, "ancient", "hook:agent", model.NotifyBatchOnly, 1800)
	if len(received) != 0 {
		t.Fatal("replayed backlog synchronously")
	}
	if _, _, err := st.RetryJob(ctx, "job-rerun"); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"hook:other", "hook:agent"} {
		if _, _, err := st.EditBatch(ctx, "moved", store.BatchEdit{BatchFields: store.BatchFields{NotifierRef: new(ref)}}); err != nil {
			t.Fatal(err)
		}
	}
	e.SetTTLMinutes(1)
	if err := e.retryPending(ctx); err != nil {
		t.Fatal(err)
	}
	if len(received) != 1 {
		t.Fatalf("expected one digest, got %d", len(received))
	}
	p := <-received
	if len(p.Jobs) != 2 || p.Jobs[0].BatchID != "keep" || p.Jobs[1].BatchID != "also-keep" {
		t.Fatalf("bad recovery %+v", p)
	}
	e.SetTTLMinutes(120)
	e.OnJobTerminal(ctx, old)
	if err := e.retryPending(ctx); err != nil {
		t.Fatal(err)
	}
	logs, err := st.ListNotificationLogs(ctx, store.NotificationFilter{})
	if err != nil || len(logs) != 6 || len(received) != 0 {
		t.Fatalf("replayed expired jobs %+v %v", logs, err)
	}
	want := map[string]string{"keep": "sent", "also-keep": "sent", "old": "expired", "ancient": "expired", "moved": "skipped", "rerun": "skipped"}
	for _, l := range logs {
		if want[l.BatchID] != l.Status {
			t.Fatalf("unexpected status %+v", l)
		}
	}
}

func TestCommandRecoveryExpiresOldEventBeforeDigest(t *testing.T) {
	ctx, st := t.Context(), openNotifyTestStore(t)
	dir := t.TempDir()
	t.Setenv("TEST_RECEIVER", dir)
	n := &model.Notifier{Name: "stub", Kind: model.NotifierKindCommand, Enabled: true, Config: model.NotifierConfig{
		RequireTarget: true,
		CommandTemplate: `test -f "$TEST_RECEIVER/online" || exit 1
printf '%s %s %s\n' "$TARMAC_NOTIFY_TARGET" "$TARMAC_NOTIFY_EVENT" "$TARMAC_NOTIFY_MESSAGE" >> "$TEST_RECEIVER/log"`,
	}}
	if err := st.UpsertNotifier(ctx, n); err != nil {
		t.Fatal(err)
	}
	e := NewEngine(st, nil)
	defer e.Close()
	terminalJob(t, ctx, e, "obsolete", "stub:chat", model.NotifyBatchOnly, 90)
	terminalJob(t, ctx, e, "train", "stub:chat", model.NotifyBatchOnly, 0)
	terminalJob(t, ctx, e, "eval", "stub:chat", model.NotifyBatchOnly, 0)
	e.SetTTLMinutes(1)
	if err := os.WriteFile(filepath.Join(dir, "online"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := e.retryPending(ctx); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "log"))
	msg := string(raw)
	if err != nil || strings.Count(msg, "chat ") != 1 || !strings.HasPrefix(msg, "chat digest ") ||
		strings.Contains(msg, "obsolete") || !strings.Contains(msg, "train:") || !strings.Contains(msg, "eval:") {
		t.Fatalf("unexpected message %q: %v", msg, err)
	}
}
