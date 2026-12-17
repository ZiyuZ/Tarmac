package controller

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func TestEditBatchNotifierPreservesExecutionAndQueue(t *testing.T) {
	ctx, dir := t.Context(), t.TempDir()
	st, err := store.Open(filepath.Join(dir, "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	c := New(Config{DataDir: dir}, st, nil, nil, nil)
	defer c.notify.Close()
	api := httptest.NewServer(c.Handler())
	defer api.Close()
	for _, name := range []string{"orca", "off"} {
		if err := st.UpsertNotifier(ctx, &model.Notifier{Name: name, Kind: model.NotifierKindCommand,
			Enabled: name != "off", Config: model.NotifierConfig{RequireTarget: true}}); err != nil {
			t.Fatal(err)
		}
	}
	// The old channel may have been removed before the handoff.
	b := &model.Batch{ID: "exp", NotifierRef: "paseo:old", NotifyOn: model.NotifySmart, NotifyDebounceSec: 42,
		SummaryCursorAt: 10, Paused: true, UpdatedAt: 20, OnFailure: model.OnFailureStopBatch}
	if err := st.CreateBatch(ctx, b); err != nil {
		t.Fatal(err)
	}
	for _, j := range []*model.Job{
		{ID: "done", Status: model.JobStatusSucceeded, Attempt: 1, ExecutionID: "first", FinishedAt: 10},
		{ID: "running", Status: model.JobStatusRunning, Attempt: 2, ExecutionID: "alive", AssignedNode: "gpu"},
		{ID: "second", Priority: 1}, {ID: "first", Priority: 9},
	} {
		j.BatchID, j.Name, j.Command = b.ID, j.ID, []string{"true"}
		if err := st.CreateJob(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	snapshot := func() []byte {
		t.Helper()
		jobs, err := st.ListJobs(ctx, store.JobFilter{BatchID: b.ID})
		if err != nil || len(jobs) != 4 {
			t.Fatal(jobs, err)
		}
		attempts, err := st.ListJobAttempts(ctx, "done")
		if err != nil || len(attempts) != 1 {
			t.Fatal(attempts, err)
		}
		data, err := json.Marshal([]any{jobs, attempts})
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	before := snapshot()
	url := api.URL + "/api/batches/"
	events, stop := c.events.Subscribe()
	defer stop()
	for _, invalid := range []string{
		`{}`, `{"notifier_ref":null}`, `{"notifier_ref":" "}`, `{"notifier_ref":"orca"}`,
		`{"notifier_ref":"unknown:secret"}`, `{"notifier_ref":"off:secret","notify_on":"none"}`,
		`{"notifier_ref":"orca:secret","notify_on":"invalid"}`, `{"notifier_ref":"orca:secret","notify_on":null}`,
		`{"notifier_ref":"orca:secret","paused":false}`,
	} {
		code, data := doJSONReq(t, "PATCH", url+b.ID, json.RawMessage(invalid))
		if code != 400 || strings.Contains(string(data), "secret") {
			t.Fatalf("invalid patch %s: %d %s", invalid, code, data)
		}
	}
	patch := map[string]string{"notifier_ref": " orca : new "}
	if code, _ := doJSONReq(t, "PATCH", url+"missing", patch); code != 404 {
		t.Fatal(code)
	}
	original, err := st.GetBatch(ctx, b.ID)
	if err != nil || original.NotifierRef != b.NotifierRef || len(events) != 0 {
		t.Fatal(original, err)
	}
	code, data := doJSONReq(t, "PATCH", url+b.ID, patch)
	if code != 200 || len(events) != 1 {
		t.Fatalf("patch: %d %s, %d events", code, data, len(events))
	}
	original.NotifierRef = "orca:new"
	got, err := st.GetBatch(ctx, b.ID)
	ev := <-events
	if err != nil || *got != *original || ev.Type != "batch_updated" || strings.TrimSpace(string(data)) != string(ev.Data) {
		t.Fatalf("unexpected batch: %+v, event %+v, %v", got, ev, err)
	}
	if !bytes.Equal(before, snapshot()) || c.queueRevision != 0 {
		t.Fatal("notification edit changed jobs, attempts or queue")
	}
	if logs, err := st.ListNotificationLogs(ctx, store.NotificationFilter{BatchID: b.ID}); err != nil || len(logs) != 0 {
		t.Fatal("unexpected delivery", logs, err)
	}
}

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

func TestBatchConfigEditsAffectOnlyFutureSubmissions(t *testing.T) {
	env := setupTestController(t)
	ctx := t.Context()
	before, after := t.TempDir(), t.TempDir()
	if err := env.store.UpsertNotifier(ctx, &model.Notifier{Name: "orca", Enabled: true, Kind: model.NotifierKindCommand, Config: model.NotifierConfig{RequireTarget: true}}); err != nil {
		t.Fatal(err)
	}
	batch := &model.Batch{ID: "policies", ProjectDir: before, NotifyOn: model.NotifyEveryJob, NotifierRef: "orca:chat:a", UpdatedAt: 7, Paused: true}
	j := &model.Job{ID: "original", BatchID: batch.ID, Name: "old", Command: []string{"true"}}
	if _, err := env.store.SubmitJobs(ctx, batch, []store.JobSubmission{{Job: j}}); err != nil {
		t.Fatal(err)
	}
	if err := env.store.InsertNotificationLog(ctx, &model.NotificationLog{BatchID: batch.ID, EventType: "job_done", Status: "pending", Payload: "{}"}); err != nil {
		t.Fatal(err)
	}
	checkReceipt := func(want string) {
		t.Helper()
		rows, err := env.store.ListNotificationLogs(ctx, store.NotificationFilter{BatchID: batch.ID})
		if err != nil || len(rows) != 1 || rows[0].Status != want {
			t.Fatal(rows, err)
		}
	}
	patch := func(want int, fields map[string]any) {
		t.Helper()
		if code, body := doJSONReq(t, "PATCH", env.baseURL+"/api/batches/"+batch.ID, fields); code != want {
			t.Fatalf("patch: %d %s", code, body)
		}
	}
	for k, v := range map[string]any{"on_failure": "ignore", "notify_debounce_sec": 601, "project_dir": "relative", "notify_on": "bad", "notify_unknown": true, "notifier_ref": nil, "expected": map[string]string{}} {
		patch(400, map[string]any{k: v})
	}
	patch(400, map[string]any{"notify_debounce_sec": -1})
	patch(400, map[string]any{"project_dir": after, "notifier_ref": "orca"})
	patch(200, map[string]any{"expected": map[string]any{"project_dir": before}, "project_dir": after, "on_failure": "stop_batch", "notify_debounce_sec": 42})
	checkReceipt("pending")
	patch(409, map[string]any{"expected": map[string]any{"project_dir": before}, "notify_on": "none"})
	patch(200, map[string]any{"notify_on": "batch_only"})
	checkReceipt("skipped")
	got, err := env.store.GetBatch(ctx, batch.ID)
	if err != nil || got.UpdatedAt != 7 || !got.Paused || got.ProjectDir != after || got.OnFailure != model.OnFailureStopBatch ||
		got.NotifyOn != model.NotifyBatchOnly || got.NotifyDebounceSec != 42 || got.NotifierRef != "orca:chat:a" {
		t.Fatalf("batch: %+v %v", got, err)
	}
	next := &model.Job{ID: "next", BatchID: batch.ID, Name: "next", Command: []string{"true"}}
	if _, err := env.store.SubmitJobs(ctx, batch, []store.JobSubmission{{Job: next}}); err != nil {
		t.Fatal(err)
	}
	old, err := env.store.GetJob(ctx, j.ID)
	if err != nil || old.WorkDir != before || old.Status != model.JobStatusQueued || old.ConfigRevision != 1 || next.WorkDir != after {
		t.Fatalf("old: %+v new: %+v %v", old, next, err)
	}
	patch(200, map[string]any{"notifier_ref": "", "project_dir": "", "notify_debounce_sec": 0})
	got, err = env.store.GetBatch(ctx, batch.ID)
	if err != nil || got.ProjectDir != "" || got.NotifierRef != "" || got.NotifyDebounceSec != 30 {
		t.Fatal(got, err)
	}
}

func TestEditArchivedBatchDoesNotRestoreOrChangeRetention(t *testing.T) {
	env := setupTestController(t)
	ctx := t.Context()
	seedArchiveBatch(t, env.store, "x", model.Job{Status: model.JobStatusSucceeded})
	if _, err := env.store.ArchiveCompletedBatches(ctx, []string{"x"}, nil); err != nil {
		t.Fatal(err)
	}
	before, err := env.store.GetBatch(ctx, "x")
	if err != nil {
		t.Fatal(err)
	}
	url := env.baseURL + "/api/batches/x"
	if code, body := doJSONReq(t, "PATCH", url, map[string]string{"notify_on": "none"}); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	got, err := env.store.GetBatch(ctx, "x")
	before.NotifyOn = model.NotifyNone
	if err != nil || *got != *before {
		t.Fatal(got, err)
	}
	if err := env.store.ClaimPurge(ctx, "x", got.ArchiveToken, false); err != nil {
		t.Fatal(err)
	}
	if code, body := doJSONReq(t, "PATCH", url, map[string]string{"notify_on": "smart"}); code != 409 {
		t.Fatalf("%d %s", code, body)
	}
}
