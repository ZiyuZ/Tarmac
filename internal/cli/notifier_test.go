package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestOrcaPresetEndToEnd(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Orca's CLI")
	// Capture arguments exactly, without ever contacting a real chat.
	if err := os.WriteFile(path, []byte(`#!/bin/sh
case "$*" in
  "agent list --environment local --json") exit 0 ;;
esac
printf '%s\0' "$@" >> "$0.args"
`), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ORCA_CLI_COMMAND", path)
	t.Setenv("ORCA_AGENT_SESSION_ID", "chat-a")
	t.Setenv("PASEO_AGENT_ID", "")
	t.Setenv("TARMAC_NOTIFY_REF", "")
	addr := startCLIEnv(t)
	for _, created := range []bool{true, false} {
		raw := runCLI(t, "-a", addr, "notifier", "install", "orca")
		var result struct{ Created, OK bool }
		if err := json.Unmarshal([]byte(raw), &result); err != nil || !result.OK || result.Created != created {
			t.Fatalf("unexpected install result: %s (%v)", raw, err)
		}
	}
	if _, err := os.Stat(path + ".args"); !os.IsNotExist(err) {
		t.Fatalf("installation sent a message: %v", err)
	}
	for _, id := range []string{"chat-a", "chat-b"} {
		t.Setenv("ORCA_AGENT_SESSION_ID", id)
		batch := "run-$(echo injected)-" + id
		runCLI(t, "-a", addr, "run", "--notify-self", "--batch", batch, "--work-dir", dir, "--", "echo private-output")
		var logs []model.NotificationLog
		for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(30 * time.Millisecond) {
			if _, _, err := newAPIClient(addr).doJSON(t.Context(), http.MethodGet, "/api/notifications", nil, &logs); err != nil {
				t.Fatal(err)
			}
			if len(logs) > 0 && logs[0].BatchID == batch && logs[0].Status != "pending" {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("missing delivery receipt")
			}
		}
		if logs[0].Status != "sent" || logs[0].NotifierName != "orca" || logs[0].EventType != "batch_summary" {
			t.Fatalf("unexpected delivery: %+v", logs[0])
		}
		data, err := os.ReadFile(path + ".args")
		want := strings.Join([]string{"agent", "send", "--environment", "local", "--id", "orca_session_id:" + id, "--text",
			"Tarmac notification: Batch " + batch + " complete. New results: 1 succeeded, 0 failed/blocked, 0 cancelled.", ""}, "\x00")
		if err != nil || string(data) != want {
			t.Fatalf("unexpected Orca arguments: %q (%v)", data, err)
		}
		if err := os.Remove(path + ".args"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOrcaInstallRespectsExistingChannel(t *testing.T) {
	addr := startCLIEnv(t)
	client := newAPIClient(addr)
	existing := model.Notifier{Name: "orca", Kind: model.NotifierKindWebhook, Enabled: false}
	if _, _, err := client.doJSON(t.Context(), http.MethodPost, "/api/notifiers", existing, nil); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if Run([]string{"-a", addr, "notifier", "install", "--cli", "/path/to/orca", "orca"}, &stdout, &stderr) == 0 || !strings.Contains(stderr.String(), "already exists") {
		t.Fatal("accepted a conflicting channel", stderr.String())
	}
	var list []model.Notifier
	if _, _, err := client.doJSON(t.Context(), http.MethodGet, "/api/notifiers", nil, &list); err != nil || len(list) != 1 || list[0].Enabled || list[0].Kind != existing.Kind {
		t.Fatalf("channel changed: %+v %v", list, err)
	}
	for _, path := range []string{"", "orca", "/bad\npath", "/tmp/{{.Target}}"} {
		if _, err := orcaPreset(path); err == nil {
			t.Errorf("accepted CLI path %q", path)
		}
	}
}

func TestEditBatchRecipientAndShow(t *testing.T) {
	addr := startCLIEnv(t)
	client := newAPIClient(addr)
	for _, name := range []string{"paseo", "orca"} {
		n := model.Notifier{Name: name, Enabled: true, Kind: model.NotifierKindCommand,
			Config: model.NotifierConfig{RequireTarget: true, CommandTemplate: "false"}}
		if _, _, err := client.doJSON(t.Context(), http.MethodPost, "/api/notifiers", n, nil); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TARMAC_NOTIFY_REF", "")
	t.Setenv("ORCA_AGENT_SESSION_ID", "orca_session_id:new")
	t.Setenv("PASEO_AGENT_ID", "")
	var job model.Job
	out := runCLI(t, "-a", addr, "run", "--node", "absent", "--batch", "exp", "--notify", "paseo:old", "--notify-on", "failure_only", "--", "true")
	if err := json.Unmarshal([]byte(out), &job); err != nil {
		t.Fatal(err)
	}
	edit := func(wantRef string, wantPolicy model.NotifyPolicy, flags ...string) {
		t.Helper()
		args := append([]string{"-a", addr, "edit", "--batch"}, flags...)
		out := runCLI(t, append(args, "exp")...)
		var updated model.Batch
		if err := json.Unmarshal([]byte(out), &updated); err != nil || updated.NotifierRef != wantRef || updated.NotifyOn != wantPolicy {
			t.Fatalf("edit output: %s, %v", out, err)
		}
		var shown struct {
			Batch model.Batch
			Jobs  []model.Job
		}
		out = runCLI(t, "-a", addr, "show", "--batch", "exp")
		if err := json.Unmarshal([]byte(out), &shown); err != nil || shown.Batch != updated || shown.Jobs != nil {
			t.Fatalf("batch settings: %s, %v", out, err)
		}
		out = runCLI(t, "-a", addr, "show", "--batch", "--full", "exp")
		if err := json.Unmarshal([]byte(out), &shown); err != nil || shown.Batch != updated || len(shown.Jobs) != 1 ||
			shown.Jobs[0].ID != job.ID || shown.Jobs[0].Status != model.JobStatusQueued {
			t.Fatalf("show after edit: %s, %v", out, err)
		}
	}
	edit("orca:new", model.NotifyFailureOnly, "--notify-self")
	edit("paseo:host:other", model.NotifyFailureOnly, "--notify", "paseo:host:other")
	edit("orca:other", model.NotifyNone, "--notify", "orca:other", "--notify-on", "none")
	t.Setenv("ORCA_AGENT_SESSION_ID", "")
	t.Setenv("PASEO_AGENT_ID", "current")
	edit("paseo:current", model.NotifyNone, "--notify-self")
	edit("paseo:current", model.NotifyBatchOnly, "--notify-self", "--notify-on", "batch_only")
	edit("paseo:current", model.NotifyEveryJob, "--notify-on", "every_job")
	if out := runCLI(t, "-a", addr, "show", "exp"); !strings.Contains(out, "paseo:current") {
		t.Fatalf("show missed batch recipient: %s", out)
	}
}
