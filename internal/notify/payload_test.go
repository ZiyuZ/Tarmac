package notify

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func TestFailureNotificationContainsOnlyJobSummary(t *testing.T) {
	for _, kind := range []model.NotifierKind{model.NotifierKindWebhook, model.NotifierKindCommand} {
		t.Run(string(kind), func(t *testing.T) {
			st := openNotifyTestStore(t)
			ctx := t.Context()
			file := filepath.Join(t.TempDir(), "received")
			n := &model.Notifier{Name: "receiver", Kind: kind, Enabled: true}
			if kind == model.NotifierKindWebhook {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					body, err := io.ReadAll(r.Body)
					if err != nil {
						t.Error(err)
					}
					if err := os.WriteFile(file, body, 0600); err != nil {
						t.Error(err)
					}
				}))
				defer srv.Close()
				n.Config.URL = srv.URL
			} else {
				t.Setenv("NOTIFY_OUTPUT", file)
				n.Config.CommandTemplate = `cat > "$NOTIFY_OUTPUT" && printf %s "$TARMAC_NOTIFY_MESSAGE" > "$NOTIFY_OUTPUT.msg"`
			}
			if err := st.UpsertNotifier(ctx, n); err != nil {
				t.Fatal(err)
			}
			batch := &model.Batch{ID: "batch", NotifyOn: model.NotifyFailureOnly, NotifierRef: n.Name}
			if err := st.CreateBatch(ctx, batch); err != nil {
				t.Fatal(err)
			}

			job := &model.Job{
				ID: "j", BatchID: batch.ID, Name: "train", Status: model.JobStatusFailed,
				Env: map[string]string{"TOKEN": "private-token"}, Command: []string{"private-command"},
				GitCommit: "private-commit", GitDirty: true, FailureReason: strings.Repeat("private-error", 1024),
				SyncSummary: &model.SyncSummary{Uploaded: []string{"private-file"}},
			}
			wantJob := map[string]any{"id": "j", "name": "train", "status": "failed", "attempt": float64(0), "execution_id": ""}
			wantMsg := "Job train (j) failed"
			if kind == model.NotifierKindCommand {
				job.AssignedNode, job.ExitCode = "local", new(42)
				wantJob["assigned_node"], wantJob["exit_code"] = "local", float64(42)
				wantMsg += " (exit code 42)"
			}
			if err := st.CreateJob(ctx, job); err != nil {
				t.Fatal(err)
			}
			e := NewEngine(st, nil)
			defer e.Close()
			e.OnJobTerminal(ctx, job)
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			// Decode independently of Payload to catch unexpected fields on the wire.
			var body struct {
				Message string           `json:"message"`
				Jobs    []map[string]any `json:"jobs"`
			}
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(raw), "private-") || body.Message != wantMsg || !reflect.DeepEqual(body.Jobs, []map[string]any{wantJob}) {
				t.Fatalf("unexpected notification fields (%d bytes)", len(raw))
			}
			if kind == model.NotifierKindCommand {
				if msg, err := os.ReadFile(file + ".msg"); err != nil || string(msg) != wantMsg {
					t.Fatalf("unexpected command message %q, %v", msg, err)
				}
			}
			logs, err := st.ListNotificationLogs(ctx, store.NotificationFilter{BatchID: batch.ID})
			if err != nil || len(logs) != 1 || logs[0].Status != "sent" || logs[0].Payload != string(raw) || logs[0].Error != "" {
				t.Fatalf("receipt does not match delivered summary: %v", err)
			}
		})
	}
}

func TestDeliveryErrorsOmitReceiverSecrets(t *testing.T) {
	for _, tc := range []struct {
		name   string
		kind   model.NotifierKind
		config model.NotifierConfig
		want   string
	}{
		{"command", model.NotifierKindCommand, model.NotifierConfig{CommandTemplate: "echo private-token >&2; exit 42"}, "exit status 42"},
		{"invalid URL", model.NotifierKindWebhook, model.NotifierConfig{URL: "http://%/private-token"}, "invalid webhook URL"},
		{"request failure", model.NotifierKindWebhook, model.NotifierConfig{URL: "unknown://localhost/?key=private-token"}, "unsupported protocol"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := openNotifyTestStore(t)
			ctx := t.Context()
			n := &model.Notifier{Name: "probe", Kind: tc.kind, Enabled: true, Config: tc.config}
			if err := st.UpsertNotifier(ctx, n); err != nil {
				t.Fatal(err)
			}
			e := NewEngine(st, nil)
			defer e.Close()
			err := e.SendTest(ctx, n.Name)
			if err == nil || strings.Contains(err.Error(), "private-token") || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("unexpected receiver error: %v", err)
			}
			logs, logErr := st.ListNotificationLogs(ctx, store.NotificationFilter{BatchID: "test"})
			if logErr != nil || len(logs) != 1 || logs[0].Error != err.Error() {
				t.Fatalf("unexpected delivery receipt: %v", logErr)
			}
		})
	}
}

func TestWriteRestrictedFailureExplainedInNotification(t *testing.T) {
	st := openNotifyTestStore(t)
	ctx := t.Context()
	file := filepath.Join(t.TempDir(), "received")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		if err := os.WriteFile(file, body, 0600); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()

	n := &model.Notifier{Name: "receiver", Kind: model.NotifierKindWebhook, Enabled: true, Config: model.NotifierConfig{URL: srv.URL}}
	if err := st.UpsertNotifier(ctx, n); err != nil {
		t.Fatal(err)
	}
	batch := &model.Batch{ID: "batch", NotifyOn: model.NotifyFailureOnly, NotifierRef: n.Name}
	if err := st.CreateBatch(ctx, batch); err != nil {
		t.Fatal(err)
	}
	job := &model.Job{
		ID: "j1", BatchID: batch.ID, Name: "train", Status: model.JobStatusFailed,
		Command:  []string{"python", "train.py"},
		ExitCode: new(1), FailureKind: model.FailureWriteRestriction, FailureReason: "exit 1 (" + model.WriteRestrictedReason + ")",
	}
	if err := st.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	e := NewEngine(st, nil)
	defer e.Close()
	e.OnJobTerminal(ctx, job)

	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("read delivered payload: %v", err)
	}
	var payload Payload
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	if !strings.Contains(payload.Message, model.WriteRestrictedReason) {
		t.Fatalf("expected message to include write restriction reason, got %q", payload.Message)
	}
	if len(payload.Jobs) != 1 || !payload.Jobs[0].WriteRestricted {
		t.Fatalf("expected JobSummary.WriteRestricted=true, got %+v", payload.Jobs)
	}
}
