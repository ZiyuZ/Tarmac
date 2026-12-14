package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCallbackFlags(t *testing.T) {
	t.Setenv("ORCA_AGENT_SESSION_ID", "")
	t.Setenv("PASEO_AGENT_ID", "test-agent")
	t.Setenv("TARMAC_NOTIFY_REF", "")
	file := filepath.Join(t.TempDir(), "jobs.yaml")
	if err := os.WriteFile(file, []byte("jobs:\n  - command: [echo, test]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	type submitted struct {
		Ref    string `json:"notifier_ref"`
		Policy string `json:"notify_on"`
	}
	requests := make(chan submitted, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || (r.URL.Path != "/api/jobs" && r.URL.Path != "/api/batches/submit") {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		var body submitted
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		requests <- body
		_, _ = w.Write([]byte("{}"))
	}))
	defer server.Close()
	for _, tc := range []struct {
		args []string
		want submitted
	}{
		{[]string{"run", "--notify-self", "--", "echo", "test"}, submitted{"paseo:test-agent", "batch_only"}},
		{[]string{"submit", "--notify-self", "--notify-on", "failure_only", file}, submitted{"paseo:test-agent", "failure_only"}},
		{[]string{"submit", "--notify", "hook:custom", "--notify-on", "smart", file}, submitted{"hook:custom", "smart"}},
		{[]string{"run", "--notify", "static", "--", "true"}, submitted{"static", ""}},
		{[]string{"submit", file}, submitted{}},
	} {
		runCLI(t, append([]string{"-a", server.URL}, tc.args...)...)
		if got := <-requests; got != tc.want {
			t.Fatalf("args %v: got %+v, want %+v", tc.args, got, tc.want)
		}
	}
	t.Setenv("PASEO_AGENT_ID", "")
	t.Setenv("ORCA_AGENT_SESSION_ID", " orca_session_id:chat-a ")
	runCLI(t, "-a", server.URL, "submit", "--notify-self", file)
	if got := <-requests; got != (submitted{"orca:chat-a", "batch_only"}) {
		t.Fatalf("Orca route: %+v", got)
	}
	runCLI(t, "-a", server.URL, "submit", file)
	if got := <-requests; got != (submitted{}) {
		t.Fatalf("unexpected implicit route: %+v", got)
	}
	t.Setenv("PASEO_AGENT_ID", "test-agent")
	t.Setenv("TARMAC_NOTIFY_REF", "hook:host:receiver")
	runCLI(t, "-a", server.URL, "submit", "--notify-self", file)
	if got := <-requests; got != (submitted{"hook:host:receiver", "batch_only"}) {
		t.Fatalf("env override: %+v", got)
	}
}

func TestCallbackConflictsRejectBeforeSubmission(t *testing.T) {
	t.Setenv("ORCA_AGENT_SESSION_ID", "")
	t.Setenv("PASEO_AGENT_ID", "test-agent")
	t.Setenv("TARMAC_NOTIFY_REF", "")
	t.Setenv("CODEX_THREAD_ID", "thread")
	t.Setenv("CODEX_SESSION_ID", "session")
	file := filepath.Join(t.TempDir(), "jobs.yaml")
	if err := os.WriteFile(file, []byte("notify_on: batch_only\nnotifier_ref: paseo:other\njobs:\n  - command: [echo, test]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("invalid flags sent a submission") }))
	defer server.Close()
	reject := func(want string, args ...string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if Run(append([]string{"-a", server.URL}, args...), &stdout, &stderr) == 0 || !strings.Contains(stderr.String(), want) {
			t.Fatalf("expected %q, got %s", want, stderr.String())
		}
	}
	reject("either", "run", "--notify-self", "--notify", "hook:other", "--", "true")
	reject("notifier_ref", "submit", "--notify-self", file)
	reject("notifier_ref", "submit", "--notify", "paseo:test-agent", file)
	reject("notify_on", "submit", "--notify-on", "every_job", file)
	reject("notify_on", "run", "--notify-self", "--notify-on", "none", "--", "true")
	t.Setenv("TARMAC_NOTIFY_REF", "missing-target:")
	reject("TARMAC_NOTIFY_REF", "run", "--notify-self", "--", "true")
	t.Setenv("TARMAC_NOTIFY_REF", "")
	t.Setenv("ORCA_AGENT_SESSION_ID", "chat")
	reject("both Orca and Paseo", "run", "--notify-self", "--", "true")
	t.Setenv("PASEO_AGENT_ID", "")
	for _, bad := range []string{"orca_session_id:", "chat other", "chat\nother", "bot:unknown"} {
		t.Setenv("ORCA_AGENT_SESSION_ID", bad)
		reject("ORCA_AGENT_SESSION_ID", "run", "--notify-self", "--", "true")
	}
	t.Setenv("ORCA_AGENT_SESSION_ID", "")
	reject("PASEO_AGENT_ID", "run", "--notify-self", "--", "true")
}

func TestNotifySelfRequiresRegisteredPreset(t *testing.T) {
	t.Setenv("ORCA_AGENT_SESSION_ID", "")
	t.Setenv("PASEO_AGENT_ID", "test-agent")
	t.Setenv("TARMAC_NOTIFY_REF", "")
	var stdout, stderr bytes.Buffer
	if Run([]string{"run", "-a", startCLIEnv(t), "--notify-self", "--", "true"}, &stdout, &stderr) == 0 || !strings.Contains(stderr.String(), "not registered") {
		t.Fatalf("expected unregistered preset error, got %s", stderr.String())
	}
}
