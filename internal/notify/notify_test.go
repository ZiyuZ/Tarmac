package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func openNotifyTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "notify.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestSmartFailureCoalescing(t *testing.T) {
	st := openNotifyTestStore(t)
	ctx := context.Background()

	var mu sync.Mutex
	var received []Payload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p Payload
		if err := json.NewDecoder(r.Body).Decode(&p); err == nil {
			mu.Lock()
			received = append(received, p)
			mu.Unlock()
		}
		w.WriteHeader(http.StatusOK)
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
		ID:                "b-smart",
		NotifyOn:          model.NotifySmart,
		NotifierRef:       "hook",
		NotifyDebounceSec: 1, // 1s coalescing window
	}
	if err := st.CreateBatch(ctx, batch); err != nil {
		t.Fatal(err)
	}

	j1 := &model.Job{ID: "j1", BatchID: "b-smart", Name: "j1", Command: []string{"false"}, Status: model.JobStatusFailed, FinishedAt: model.NowUnix()}
	j2 := &model.Job{ID: "j2", BatchID: "b-smart", Name: "j2", Command: []string{"false"}, Status: model.JobStatusFailed, FinishedAt: model.NowUnix()}
	j3 := &model.Job{ID: "j3", BatchID: "b-smart", Name: "j3", Command: []string{"sleep"}, Status: model.JobStatusRunning}
	retried := &model.Job{ID: "retried", BatchID: batch.ID, Name: "retried", Command: []string{"false"}, Status: model.JobStatusFailed, Attempt: 1, ExecutionID: "old"}
	for _, j := range []*model.Job{j1, j2, j3, retried} {
		if err := st.CreateJob(ctx, j); err != nil {
			t.Fatal(err)
		}
	}

	eng := NewEngine(st, srv.Client())
	defer eng.Close()

	// A failure superseded before the debounce timer fires must be dropped.
	eng.OnJobTerminal(ctx, retried)
	if _, _, err := st.RetryJob(ctx, retried.ID); err != nil {
		t.Fatal(err)
	}
	// Two failures within 1s window while j3 is still running.
	eng.OnJobTerminal(ctx, j1)
	eng.OnJobTerminal(ctx, j2)
	if _, _, err := st.EditBatch(ctx, batch.ID, store.BatchEdit{BatchFields: store.BatchFields{NotifierRef: new("hook:new-chat")}}); err != nil {
		t.Fatal(err)
	}
	// Mutating the caller’s copy must not change the queued failure receipt.
	j1.Attempt++
	j1.ExecutionID = "next"
	j1.Status = model.JobStatusRunning

	// Wait for debounce window to flush.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(received)
		mu.Unlock()
		if n == 1 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	mu.Lock()
	if len(received) != 1 {
		mu.Unlock()
		t.Fatalf("expected 1 coalesced failure_batch notification, got %d", len(received))
	}
	p := received[0]
	mu.Unlock()

	if p.EventType != "failure_batch" || p.Target != "new-chat" || p.FailedCount != 2 || len(p.Jobs) != 2 {
		t.Fatalf("unexpected coalesced payload: %+v", p)
	}
	for _, j := range p.Jobs {
		if j.Attempt != 0 || j.ExecutionID != "" || j.Status != model.JobStatusFailed {
			t.Fatalf("queued failure changed: %+v", j)
		}
	}

	// Finishing the remaining work must not repeat the early failure alert.
	for _, j := range []*model.Job{j3, retried} {
		j.Status = model.JobStatusSucceeded
		j.Attempt++
		j.ExecutionID = "new-" + j.ID
		if err := st.UpdateJob(ctx, j); err != nil {
			t.Fatal(err)
		}
		eng.OnJobTerminal(ctx, j)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(received) != 2 || received[1].EventType != "batch_summary" || received[1].FailedCount != 0 || received[1].SucceededCount != 2 || len(received[1].Jobs) != 2 {
		t.Fatalf("unexpected final summary: %+v", received)
	}
}

func TestSummaryFollowsAttemptsAcrossConcurrentCallbacksAndRestart(t *testing.T) {
	st := openNotifyTestStore(t)
	ctx := context.Background()

	var mu sync.Mutex
	var received []Payload
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p Payload
		if err := json.NewDecoder(r.Body).Decode(&p); err == nil {
			mu.Lock()
			received = append(received, p)
			mu.Unlock()
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	_ = st.UpsertNotifier(ctx, &model.Notifier{
		Name:    "hook",
		Kind:    model.NotifierKindWebhook,
		Config:  model.NotifierConfig{URL: srv.URL},
		Enabled: true,
	})
	_ = st.CreateBatch(ctx, &model.Batch{
		ID:          "b-cursor",
		NotifyOn:    model.NotifySmart,
		NotifierRef: "hook",
	})

	j1 := &model.Job{ID: "j1", BatchID: "b-cursor", Name: "j1", Command: []string{"true"}, Status: model.JobStatusSucceeded, FinishedAt: model.NowUnix()}
	_ = st.CreateJob(ctx, j1)

	eng := NewEngine(st, srv.Client())
	defer eng.Close()

	// Batch finishes with j1.
	eng.OnJobTerminal(ctx, j1)
	// Switching the channel must not reset the per-execution summary receipts.
	if err := st.UpsertNotifier(ctx, &model.Notifier{Name: "other", Kind: model.NotifierKindWebhook,
		Config: model.NotifierConfig{URL: srv.URL}, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.EditBatch(ctx, j1.BatchID, store.BatchEdit{BatchFields: store.BatchFields{NotifierRef: new("other:new-chat")}}); err != nil {
		t.Fatal(err)
	}
	eng.OnJobTerminal(ctx, j1)

	// A second job finishes in exactly the same second.
	j2 := &model.Job{ID: "j2", BatchID: "b-cursor", Name: "j2", Command: []string{"true"}, Status: model.JobStatusSucceeded, FinishedAt: j1.FinishedAt}
	if err := st.CreateJob(ctx, j2); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { eng.OnJobTerminal(ctx, j2) })
	}
	wg.Wait()

	// A retry with a different execution and an earlier wall timestamp must
	// be delivered, while duplicate callbacks remain suppressed across restart.
	next := NewEngine(st, srv.Client())
	defer next.Close()
	next.OnJobTerminal(ctx, j2)
	j1.Attempt++
	j1.ExecutionID = "retry"
	j1.FinishedAt--
	if err := st.UpdateJob(ctx, j1); err != nil {
		t.Fatal(err)
	}
	next.OnJobTerminal(ctx, j1)
	next.OnJobTerminal(ctx, j1)
	mu.Lock()
	defer mu.Unlock()
	if len(received) != 3 {
		t.Fatalf("expected 3 batch_summary notifications, got %d", len(received))
	}
	if len(received[2].Jobs) != 1 || received[2].Jobs[0].ExecutionID != "retry" || received[2].Jobs[0].Attempt != j1.Attempt {
		t.Fatalf("missing retry: %+v", received[2].Jobs)
	}
	if len(received[0].Jobs) != 1 || received[0].Jobs[0].ID != "j1" {
		t.Fatalf("expected first summary to contain only j1, got %+v", received[0].Jobs)
	}
	if received[1].Target != "new-chat" || len(received[1].Jobs) != 1 || received[1].Jobs[0].ID != "j2" {
		t.Fatalf("expected second summary to contain only newly finished j2, got %+v", received[1].Jobs)
	}
}

func TestCommandNotifier(t *testing.T) {
	st := openNotifyTestStore(t)
	ctx := context.Background()
	outFile := filepath.Join(t.TempDir(), "notified.txt")

	_ = st.UpsertNotifier(ctx, &model.Notifier{
		Name: "cmd",
		Kind: model.NotifierKindCommand,
		Config: model.NotifierConfig{
			CommandTemplate: "echo '{{.EventType}}:{{.BatchID}}:{{.Target}}' > " + outFile,
		},
		Enabled: true,
	})
	_ = st.CreateBatch(ctx, &model.Batch{
		ID:          "b-cmd",
		NotifyOn:    model.NotifyBatchOnly,
		NotifierRef: "cmd:thread_99",
	})
	j1 := &model.Job{ID: "j1", BatchID: "b-cmd", Name: "j1", Command: []string{"true"}, Status: model.JobStatusSucceeded, FinishedAt: model.NowUnix()}
	_ = st.CreateJob(ctx, j1)

	eng := NewEngine(st, nil)
	defer eng.Close()
	eng.OnJobTerminal(ctx, j1)

	b, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("read notified.txt: %v", err)
	}
	if string(b) != "batch_summary:b-cmd:thread_99\n" {
		t.Fatalf("unexpected command output: %q", string(b))
	}
}

func TestCommandNotificationArguments(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("NOTIFY_OUTPUT", filepath.Join(dir, "received"))
	// Use a local stub instead of contacting a real agent.
	payload := Payload{EventType: "batch_summary", Target: "agent-42", Message: "Batch $HOME: \"quoted\" \nnext line"}
	body, _ := json.Marshal(payload)
	cfg := model.NotifierConfig{CommandTemplate: `printf '%s\n%s\n%s\n' "$TARMAC_NOTIFY_EVENT" "$TARMAC_NOTIFY_TARGET" "$TARMAC_NOTIFY_MESSAGE" > "$NOTIFY_OUTPUT"`}
	if err := (&Engine{}).deliverCommand(t.Context(), cfg, payload, body); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "received"))
	if err != nil || string(got) != "batch_summary\nagent-42\n"+payload.Message+"\n" {
		t.Fatalf("unexpected callback: %q %v", got, err)
	}
}
