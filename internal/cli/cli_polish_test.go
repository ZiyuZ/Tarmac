package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInterleavedFlagsAndExpandedCLI(t *testing.T) {
	var lastMethod, lastPath string
	var lastBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastMethod = r.Method
		lastPath = r.URL.RequestURI()
		lastBody = nil
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&lastBody)
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/status":
			_, _ = w.Write([]byte(`{"jobs":[{"id":"j-1","batch_id":"b-1","name":"train","status":"running"}]}`))
		case r.URL.Path == "/api/settings":
			_, _ = w.Write([]byte(`{"default_max_retries":3,"report_significant_digits":4,"auto_archive_hours":24}`))
		case r.URL.Path == "/api/batches/b-1" && r.Method == http.MethodPatch:
			_, _ = w.Write([]byte(`{"id":"b-1","on_failure":"stop_batch","project_dir":"/tmp/p","notify_debounce_sec":15}`))
		case r.URL.Path == "/api/nodes/n1/default" && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"id":"n1","is_default":true}`))
		case r.URL.Path == "/api/nodes/n1" && r.Method == http.MethodDelete:
			_, _ = w.Write([]byte(`{"deleted":"n1"}`))
		case r.URL.Path == "/api/notifiers" && r.Method == http.MethodGet:
			_, _ = w.Write([]byte(`[{"name":"orca","kind":"command","enabled":true,"config":{"require_target":true}}]`))
		case r.URL.Path == "/api/notifiers/orca/test" && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"ok":true}`))
		case r.URL.Path == "/api/notifiers/orca" && r.Method == http.MethodDelete:
			_, _ = w.Write([]byte(`{"deleted":"orca"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	run := func(args ...string) string {
		t.Helper()
		var out, errBuf bytes.Buffer
		full := append([]string{"--address", srv.URL}, args...)
		if code := Run(full, &out, &errBuf); code != 0 {
			t.Fatalf("Run(%v) failed (%d): %s", args, code, errBuf.String())
		}
		return out.String()
	}

	// Trailing -t after positional job ID works.
	statusOut := run("status", "j-1", "-t")
	if lastPath != "/api/status?job_id=j-1" || !strings.Contains(statusOut, "j-1") {
		t.Fatalf("status interleaved: path=%s out=%q", lastPath, statusOut)
	}

	// Expanded settings flags.
	run("settings", "--default-max-retries", "3", "--report-digits", "4", "--auto-archive-hours", "24", "--notify-on-web-cancel=true")
	if lastMethod != http.MethodPut || lastBody["report_significant_digits"] != float64(4) || lastBody["auto_archive_hours"] != float64(24) || lastBody["notify_on_web_cancel"] != true {
		t.Fatalf("settings patch: method=%s body=%v", lastMethod, lastBody)
	}

	// Expanded edit --batch flags.
	run("edit", "--batch", "--on-failure", "stop_batch", "--project-dir", "/tmp/p", "--notify-debounce", "15", "b-1")
	if lastMethod != http.MethodPatch || lastPath != "/api/batches/b-1" || lastBody["on_failure"] != "stop_batch" || lastBody["project_dir"] != "/tmp/p" || lastBody["notify_debounce_sec"] != float64(15) {
		t.Fatalf("edit batch: method=%s path=%s body=%v", lastMethod, lastPath, lastBody)
	}

	// Node default and rm.
	run("node", "default", "n1")
	if lastMethod != http.MethodPost || lastPath != "/api/nodes/n1/default" {
		t.Fatalf("node default: %s %s", lastMethod, lastPath)
	}
	run("node", "rm", "n1")
	if lastMethod != http.MethodDelete || lastPath != "/api/nodes/n1" {
		t.Fatalf("node rm: %s %s", lastMethod, lastPath)
	}

	// Notifier list, test, rm.
	lsOut := run("notifier", "ls", "-t")
	if !strings.Contains(lsOut, "orca") || !strings.Contains(lsOut, "command") {
		t.Fatalf("notifier ls: %q", lsOut)
	}
	run("notifier", "test", "orca")
	if lastMethod != http.MethodPost || lastPath != "/api/notifiers/orca/test" {
		t.Fatalf("notifier test: %s %s", lastMethod, lastPath)
	}
	run("notifier", "rm", "orca")
	if lastMethod != http.MethodDelete || lastPath != "/api/notifiers/orca" {
		t.Fatalf("notifier rm: %s %s", lastMethod, lastPath)
	}
}
