package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/notify"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

const cancelRoute = "hook:host:agent-a"

func setupCancelTest(t *testing.T, policy model.NotifyPolicy, jobs ...map[string]any) (*testEnv, map[string]string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)
	env := setupTestController(t)
	if err := env.store.UpsertNotifier(t.Context(), &model.Notifier{
		Name: "hook", Kind: model.NotifierKindWebhook, Enabled: true,
		Config: model.NotifierConfig{URL: server.URL, RequireTarget: true},
	}); err != nil {
		t.Fatal(err)
	}
	code, data := doJSONReq(t, "POST", env.baseURL+"/api/batches/submit", map[string]any{
		"batch_id": "cancel", "notifier_ref": cancelRoute, "notify_on": policy, "jobs": jobs,
	})
	if code != http.StatusCreated {
		t.Fatalf("submit batch: %d %s", code, data)
	}
	var result struct{ Jobs []model.Job }
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	ids := make(map[string]string)
	for _, j := range result.Jobs {
		ids[j.Name] = j.ID
	}
	return env, ids
}

func cancelReceipts(t *testing.T, env *testEnv) []*model.NotificationLog {
	t.Helper()
	logs, err := env.store.ListNotificationLogs(t.Context(), store.NotificationFilter{BatchID: "cancel"})
	if err != nil {
		t.Fatal(err)
	}
	return logs
}

func checkCancelSummary(t *testing.T, logs []*model.NotificationLog, id string, status model.JobStatus) {
	t.Helper()
	if len(logs) != 1 || logs[0].Status != "sent" || logs[0].EventType != "batch_summary" {
		t.Fatalf("expected one successful batch summary, got %v", logs)
	}
	var p notify.Payload
	if err := json.Unmarshal([]byte(logs[0].Payload), &p); err != nil {
		t.Fatal(err)
	}
	if p.Target != "host:agent-a" || len(p.Jobs) != 1 || p.Jobs[0].ID != id || p.Jobs[0].Status != status {
		t.Fatalf("unexpected notification: %s", logs[0].Payload)
	}
}

func TestCancelAcknowledgementScope(t *testing.T) {
	for _, tc := range []struct {
		name, ref string
		silent    bool
	}{
		{"same destination", cancelRoute, true},
		{"other agent", "hook:host:agent-b", false},
		{"other channel", "other:host:agent-a", false},
		{"channel alone", "hook", false},
		{"no acknowledgment", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, ids := setupCancelTest(t, model.NotifyBatchOnly, map[string]any{"name": "train", "command": []string{"true"}})
			id := ids["train"]
			url := env.baseURL + "/api/jobs/" + id
			var body any
			if tc.ref != "" {
				body = map[string]string{"acknowledged_by": tc.ref}
			}
			if code, data := doJSONReq(t, "POST", url+"/cancel", body); code != http.StatusOK {
				t.Fatalf("cancel: %d %s", code, data)
			}
			job, err := env.store.GetJob(t.Context(), id)
			if err != nil || job.Status != model.JobStatusCancelled || job.SilentCancel != tc.silent {
				t.Fatalf("cancelled job: %+v %v", job, err)
			}
			if tc.silent {
				if logs := cancelReceipts(t, env); len(logs) != 0 {
					t.Fatalf("unexpected cancellation notification: %v", logs)
				}
				if code, data := doJSONReq(t, "POST", url+"/retry", nil); code != http.StatusOK {
					t.Fatalf("retry: %d %s", code, data)
				}
				job, err = env.store.GetJob(t.Context(), id)
				if err != nil || job.Status != model.JobStatusQueued || job.SilentCancel {
					t.Fatalf("retry retained acknowledgment: %+v %v", job, err)
				}
				if code, data := doJSONReq(t, "POST", url+"/cancel", nil); code != http.StatusOK {
					t.Fatalf("cancel after retry: %d %s", code, data)
				}
			}
			checkCancelSummary(t, cancelReceipts(t, env), id, model.JobStatusCancelled)
		})
	}
}

func setWebCancelNotifications(t *testing.T, env *testEnv, enabled bool) {
	t.Helper()
	code, data := doJSONReq(t, "PUT", env.baseURL+"/api/settings", map[string]bool{"notify_on_web_cancel": enabled})
	if code != 200 {
		t.Fatalf("update notification settings: %d %s", code, data)
	}
}

func TestWebCancelNotificationScope(t *testing.T) {
	web := map[string]string{"source": "web"}
	for _, tc := range []struct {
		name    string
		enabled bool
		body    any
		silent  bool
	}{
		{"web enabled", true, web, false},
		{"web disabled", false, web, true},
		{"ordinary API", false, nil, false},
		{"another agent", false, map[string]string{"acknowledged_by": "hook:agent-b"}, false},
		{"same agent", true, map[string]string{"acknowledged_by": cancelRoute}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, ids := setupCancelTest(t, model.NotifyBatchOnly, map[string]any{"name": "train", "command": []string{"true"}})
			setWebCancelNotifications(t, env, tc.enabled)
			id := ids["train"]
			if code, data := doJSONReq(t, "POST", env.baseURL+"/api/jobs/"+id+"/cancel", tc.body); code != 200 {
				t.Fatalf("cancel: %d %s", code, data)
			}
			logs := cancelReceipts(t, env)
			if !tc.silent {
				checkCancelSummary(t, logs, id, model.JobStatusCancelled)
			} else if len(logs) != 0 {
				t.Fatalf("unexpected cancellation notification: %v", logs)
			}
		})
	}
}

func TestWebCancelSettingChangesBetweenRequests(t *testing.T) {
	env, ids := setupCancelTest(t, model.NotifyEveryJob,
		map[string]any{"name": "first", "command": []string{"true"}},
		map[string]any{"name": "next", "command": []string{"true"}, "depends_on": []string{"first"}},
		map[string]any{"name": "other", "command": []string{"true"}},
	)
	cancel := func(name string) {
		t.Helper()
		code, data := doJSONReq(t, "POST", env.baseURL+"/api/jobs/"+ids[name]+"/cancel", map[string]string{"source": "web"})
		if code != 200 {
			t.Fatalf("cancel: %d %s", code, data)
		}
	}
	setWebCancelNotifications(t, env, false)
	cancel("first")
	if logs := cancelReceipts(t, env); len(logs) != 0 {
		t.Fatalf("unexpected cancellation or blocked notification: %v", logs)
	}
	setWebCancelNotifications(t, env, true)
	cancel("other")
	logs := cancelReceipts(t, env)
	if len(logs) != 1 || logs[0].EventType != "job_done" {
		t.Fatalf("expected one final job notification, got %v", logs)
	}
	var p notify.Payload
	if json.Unmarshal([]byte(logs[0].Payload), &p) != nil || !p.BatchComplete || len(p.Jobs) != 1 || p.Jobs[0].ID != ids["other"] {
		t.Fatalf("unexpected payload: %s", logs[0].Payload)
	}
}

func TestAcknowledgedCancelBlocksDependentsQuietly(t *testing.T) {
	env, ids := setupCancelTest(t, model.NotifyEveryJob,
		map[string]any{"name": "first", "command": []string{"true"}},
		map[string]any{"name": "next", "command": []string{"true"}, "depends_on": []string{"first"}},
	)
	code, data := doJSONReq(t, "POST", env.baseURL+"/api/jobs/"+ids["first"]+"/cancel", map[string]string{"acknowledged_by": cancelRoute})
	if code != http.StatusOK {
		t.Fatalf("cancel: %d %s", code, data)
	}
	job, err := env.store.GetJob(t.Context(), ids["next"])
	if err != nil || job.Status != model.JobStatusBlocked || !job.SilentCancel {
		t.Fatalf("blocked job: %+v %v", job, err)
	}
	if logs := cancelReceipts(t, env); len(logs) != 0 {
		t.Fatalf("unexpected cancellation notification: %v", logs)
	}
}

func TestSchedulerObservesAcknowledgedCancelBeforePropagation(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(filepath.Join(t.TempDir(), "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	c := New(Config{}, st, nil, nil, nil)
	defer c.notify.Close()
	if err := st.UpsertNotifier(ctx, &model.Notifier{
		Name: "hook", Kind: model.NotifierKindCommand, Enabled: true,
		Config: model.NotifierConfig{CommandTemplate: "true"},
	}); err != nil {
		t.Fatal(err)
	}
	batch := &model.Batch{ID: "cancel", NotifyOn: model.NotifyEveryJob, NotifierRef: cancelRoute}
	first := &model.Job{ID: "first", BatchID: batch.ID, Name: "first", Command: []string{"true"}}
	next := &model.Job{ID: "next", BatchID: batch.ID, Name: "next", Command: []string{"true"}, DependsOn: []string{first.ID}}
	if _, err := st.SubmitJobs(ctx, batch, []store.JobSubmission{{Job: first}, {Job: next}}); err != nil {
		t.Fatal(err)
	}
	// Run a scheduler tick between the cancel handler's write and its cascade.
	first.Status, first.SilentCancel = model.JobStatusCancelled, true
	if err := st.UpdateJob(ctx, first); err != nil {
		t.Fatal(err)
	}
	c.scheduleQueuedJobs(ctx)
	c.handleJobTerminal(ctx, first)
	got, err := st.GetJob(ctx, next.ID)
	if err != nil || got.Status != model.JobStatusBlocked || !got.CancelAcknowledged() {
		t.Fatalf("lost cancellation acknowledgment: %+v %v", got, err)
	}
	if logs, err := st.ListNotificationLogs(ctx, store.NotificationFilter{BatchID: batch.ID}); err != nil || len(logs) != 0 {
		t.Fatalf("unexpected notification count: %d, %v", len(logs), err)
	}
}

func TestAcknowledgedWorkerCancelPreservesOtherResults(t *testing.T) {
	env, ids := setupCancelTest(t, model.NotifyBatchOnly,
		map[string]any{"name": "fast", "command": []string{"true"}, "gpus": 0},
		map[string]any{"name": "slow", "command": []string{"sleep 30"}, "gpus": 0, "depends_on": []string{"fast"}},
	)
	registerAndStartLocalNode(t, env)
	id := ids["slow"]
	waitFor := func(status model.JobStatus) *model.Job {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			job, err := env.store.GetJob(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			if job.Status == status {
				return job
			}
			if time.Now().After(deadline) || job.Status.IsTerminal() {
				t.Fatalf("waiting for %s, got %+v", status, job)
			}
		}
	}
	waitFor(model.JobStatusRunning)
	code, data := doJSONReq(t, "POST", env.baseURL+"/api/jobs/"+id+"/cancel", map[string]string{"acknowledged_by": cancelRoute})
	if code != http.StatusAccepted {
		t.Fatalf("expected async cancellation: %d %s", code, data)
	}
	if job := waitFor(model.JobStatusCancelled); !job.SilentCancel {
		t.Fatal("worker completion lost cancellation acknowledgment")
	}
	// The poller persists terminal status before delivering its summary.
	logs := cancelReceipts(t, env)
	for deadline := time.Now().Add(5 * time.Second); (len(logs) == 0 || logs[0].Status == "pending") && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
		logs = cancelReceipts(t, env)
	}
	checkCancelSummary(t, logs, ids["fast"], model.JobStatusSucceeded)
}
