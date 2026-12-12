package controller

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func TestSubmitChecksNotifierBeforeEnqueue(t *testing.T) {
	env := setupTestController(t)
	ctx := t.Context()
	for _, channel := range []*model.Notifier{
		{Name: "disabled", Kind: model.NotifierKindCommand, Enabled: false},
		{Name: "default", Kind: model.NotifierKindCommand, Enabled: true},
		{Name: "routed", Kind: model.NotifierKindWebhook, Enabled: true, Config: model.NotifierConfig{RequireTarget: true}},
	} {
		if err := env.store.UpsertNotifier(ctx, channel); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		id, ref, policy, wantError string
	}{
		{"invalid-policy", "routed:agent-a", "batch-only", "notify_on"},
		{"unregistered", "missing:agent-a", "batch_only", "not registered"},
		{"disabled", "disabled:agent-a", "every_job", "disabled"},
		{"missing-name", ":agent-a", "smart", "notifier name"},
		{"missing-target", "routed", "batch_only", "requires a target"},
		{"empty-target", "routed:   ", "every_job", "requires a target"},
		{"valid-target", "routed:agent-a", "batch_only", ""},
		{"optional-target", "default", "batch_only", ""},
		{"target-opt-out", "routed", "none", ""},
		{"no-destination", "", "batch_only", ""},
		{"opt-out", "missing:agent-a", "none", ""},
	} {
		for _, path := range []string{"/api/jobs", "/api/batches/submit"} {
			t.Run(tc.id+path, func(t *testing.T) {
				batchID := strings.ReplaceAll(t.Name(), "/", "-")
				job := map[string]any{"name": "train", "command": []string{"true"}}
				body := job
				if path == "/api/batches/submit" {
					body = map[string]any{"jobs": []map[string]any{job}}
				}
				body["batch_id"], body["notify_on"], body["notifier_ref"] = batchID, tc.policy, tc.ref
				code, data := doJSONReq(t, "POST", env.baseURL+path, body)
				if tc.wantError == "" {
					if code != http.StatusCreated {
						t.Fatalf("unexpected rejection: %d %s", code, data)
					}
					return
				}
				if code != http.StatusBadRequest || !strings.Contains(string(data), tc.wantError) || strings.Contains(string(data), "agent-a") {
					t.Fatalf("unexpected validation response: %d %s", code, data)
				}
				if _, err := env.store.GetBatch(ctx, batchID); !errors.Is(err, model.ErrNotFound) {
					t.Fatalf("rejected batch retained: %v", err)
				}
				if jobs, err := env.store.ListJobs(ctx, store.JobFilter{BatchID: batchID}); err != nil || len(jobs) != 0 {
					t.Fatalf("unexpected jobs: %+v %v", jobs, err)
				}
			})
		}
	}
}

func TestAppendUsesOriginalNotifierRoute(t *testing.T) {
	env := setupTestController(t)
	ctx := t.Context()
	channel := &model.Notifier{Name: "paseo", Kind: model.NotifierKindCommand, Enabled: true}
	if err := env.store.UpsertNotifier(ctx, channel); err != nil {
		t.Fatal(err)
	}
	submit := func(batch, name, ref, policy string, want int) {
		t.Helper()
		body := map[string]any{"batch_id": batch, "name": name, "command": []string{"true"}}
		if ref != "" {
			body["notifier_ref"] = ref
		}
		if policy != "" {
			body["notify_on"] = policy
		}
		code, data := doJSONReq(t, "POST", env.baseURL+"/api/jobs", body)
		if code != want {
			t.Fatalf("%s: %d %s", name, code, data)
		}
		if want == http.StatusConflict && (!strings.Contains(string(data), "new batch") || strings.Contains(string(data), "agent-")) {
			t.Fatalf("expected advice to use a new batch without disclosing targets: %s", data)
		}
	}
	const ref = "paseo:host:agent-a"
	submit("untargeted", "first", "paseo", "batch_only", http.StatusCreated)
	channel.Config.RequireTarget = true
	if err := env.store.UpsertNotifier(ctx, channel); err != nil {
		t.Fatal(err)
	}
	submit("untargeted", "inherit", "", "none", http.StatusBadRequest)
	submit("private", "first", ref, "batch_only", http.StatusCreated)
	submit("private", "inherit", "", "", http.StatusCreated)
	submit("private", "same", " paseo : host:agent-a ", "smart", http.StatusCreated)
	submit("private", "other-agent", "paseo:host:agent-b", "none", http.StatusConflict)
	submit("private", "other-channel", "alternate:host:agent-a", "", http.StatusConflict)
	submit("private", "no-target", "paseo", "", http.StatusConflict)
	submit("plain", "first", "", "", http.StatusCreated)
	submit("plain", "new-target", ref, "batch_only", http.StatusConflict)
	submit("silent", "first", ref, "none", http.StatusCreated)
	submit("silent", "notify-self", ref, "batch_only", http.StatusConflict)
	channel.Enabled = false
	if err := env.store.UpsertNotifier(ctx, channel); err != nil {
		t.Fatal(err)
	}
	submit("silent", "inherit", "", "batch_only", http.StatusCreated)
	submit("private", "cannot-disable", "", "none", http.StatusBadRequest)
	b, err := env.store.GetBatch(ctx, "private")
	if err != nil || b.NotifierRef != ref || b.NotifyOn != model.NotifyBatchOnly {
		t.Fatalf("stored route changed: %+v, %v", b, err)
	}
	if jobs, err := env.store.ListJobs(ctx, store.JobFilter{BatchID: "private"}); err != nil || len(jobs) != 3 {
		t.Fatalf("unexpected jobs after rejected appends: %+v %v", jobs, err)
	}
}
