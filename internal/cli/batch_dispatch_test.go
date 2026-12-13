package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestBatchDispatch(t *testing.T) {
	addr := startCLIEnv(t)
	const id = "quick-check"
	runCLI(t, "-a", addr, "run", "--batch", id, "--node", "not-registered", "--work-dir", t.TempDir(), "--", "true")
	for _, tc := range []struct {
		action string
		paused bool
		state  string
	}{
		{"pause", true, "paused"},
		{"resume", false, "enabled"},
	} {
		raw := runCLI(t, "-a", addr, tc.action, id)
		var batch model.Batch
		if err := json.Unmarshal([]byte(raw), &batch); err != nil || batch.ID != id || batch.Paused != tc.paused {
			t.Fatalf("%s returned %s", tc.action, raw)
		}
		got := runCLI(t, tc.action, "-a", addr, "-t", id)
		if !strings.Contains(got, id) || !strings.Contains(got, "dispatch "+tc.state) {
			t.Errorf("unexpected %s -t: %s", tc.action, got)
		}
		status := runCLI(t, "-a", addr, "status", "-t")
		if strings.Contains(status, "PAUSED BATCHES: "+id) != tc.paused || !strings.Contains(status, "queued") {
			t.Errorf("unexpected status after %s: %s", tc.action, status)
		}
	}
}

func TestBatchDispatchRequiresOneID(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.RequestURI)
	}))
	defer server.Close()
	for _, args := range [][]string{
		{"pause"}, {"pause", ""}, {"resume", "a", "b"}, {"pause", "--completed"},
	} {
		var out, stderr bytes.Buffer
		if Run(append([]string{"-a", server.URL}, args...), &out, &stderr) == 0 || out.Len() > 0 || stderr.Len() == 0 {
			t.Errorf("unexpected success for %q: %q, %q", args, out.String(), stderr.String())
		}
	}
}
