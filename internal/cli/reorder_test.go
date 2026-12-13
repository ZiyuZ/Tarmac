package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReorderScopes(t *testing.T) {
	const job = "/api/jobs/j-1/reorder"
	const batch = "/api/batches/j-1/reorder"
	for _, tc := range []struct {
		args []string
		uri  string
		body map[string]any
	}{
		{[]string{"--front"}, job, map[string]any{"action": "front"}},
		{[]string{"--up"}, job, map[string]any{"action": "up"}},
		{[]string{"--pos", "0"}, job, map[string]any{"action": "position", "position": 0.0}},
		{[]string{"--within-batch", "--front"}, job, map[string]any{"action": "front", "scope": "batch"}},
		{[]string{"--within-batch", "--down"}, job, map[string]any{"action": "down", "scope": "batch"}},
		{[]string{"--within-batch", "--pos", "2"}, job, map[string]any{"action": "position", "position": 2.0, "scope": "batch"}},
		{[]string{"--batch", "--front"}, batch, map[string]any{"action": "front"}},
		{[]string{"--batch", "--back"}, batch, map[string]any{"action": "back"}},
	} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			const response = `{"queue_position":2}`
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if r.Method != http.MethodPost || r.RequestURI != tc.uri || !maps.Equal(tc.body, body) {
					t.Errorf("unexpected request: %s %s %v", r.Method, r.RequestURI, body)
				}
				fmt.Fprintln(w, response)
			}))
			defer server.Close()
			args := append([]string{"-a", server.URL, "reorder"}, tc.args...)
			if got := runCLI(t, append(args, "j-1")...); strings.TrimSpace(got) != response {
				t.Errorf("unexpected output: %q", got)
			}
		})
	}
}

func TestReorderInvalidArguments(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request: %s", r.RequestURI)
	}))
	defer server.Close()
	for _, args := range [][]string{
		{"j-1"}, {"--front"}, {"--front", " "}, {"--front", "j-1", "j-2"},
		{"--up", "--front", "j-1"}, {"--back", "--pos", "0", "j-1"}, {"--pos", "-1", "j-1"},
		{"--batch", "--within-batch", "--back", "b"}, {"--batch", "--down", "b"}, {"--batch", "--pos", "0", "b"},
	} {
		var out, stderr bytes.Buffer
		code := Run(append([]string{"-a", server.URL, "reorder"}, args...), &out, &stderr)
		if code == 0 || out.Len() > 0 || stderr.Len() == 0 {
			t.Errorf("reorder %q returned %d, out=%q stderr=%q", args, code, out.String(), stderr.String())
		}
	}
}
