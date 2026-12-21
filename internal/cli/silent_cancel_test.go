package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCancelAcknowledgement(t *testing.T) {
	for _, tc := range []struct{ name, action, agent, orca, ref, want string }{
		{"paseo", "cancel", " agent-a ", "", "", "paseo:agent-a"},
		{"orca", "cancel", "", "chat-a", "", "orca:chat-a"},
		{"ambiguous", "cancel", "agent-a", "chat-a", "", ""},
		{"explicit route wins", "cancel", "agent-a", "chat-a", " hook:host:thread ", "hook:host:thread"},
		{"no identity", "cancel", "", "", "", ""},
		{"invalid override", "cancel", "agent-a", "", "hook:", ""},
		{"requeue", "requeue", "", "chat-a", "", ""},
		{"restart", "restart", "", "chat-a", "", ""},
		{"retry", "retry", "", "chat-a", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PASEO_AGENT_ID", tc.agent)
			t.Setenv("ORCA_AGENT_SESSION_ID", tc.orca)
			t.Setenv("TARMAC_NOTIFY_REF", tc.ref)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/api/jobs/job1/"+tc.action {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				}
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
				}
				if tc.want == "" {
					if len(body) != 0 {
						t.Errorf("unexpected request body: %s", body)
					}
				} else {
					var request map[string]string
					if err := json.Unmarshal(body, &request); err != nil || request["acknowledged_by"] != tc.want {
						t.Errorf("expected acknowledgment by %q, got %s (%v)", tc.want, body, err)
					}
				}
				if tc.action == "retry" {
					_, _ = w.Write([]byte(`{"id":"job1","status":"queued","command":["secret"],"env":{"TOKEN":"secret"}}`))
					return
				}
				if tc.action == "restart" {
					w.WriteHeader(http.StatusAccepted)
					_, _ = w.Write([]byte(`{"id":"job1","job_id":"job1","status":"restarting"}`))
					return
				}
				if tc.action == "requeue" {
					w.WriteHeader(http.StatusAccepted)
					_, _ = w.Write([]byte(`{"id":"job1","job_id":"job1","status":"requeuing"}`))
					return
				}
				w.WriteHeader(http.StatusAccepted)
				_, _ = w.Write([]byte(`{"job_id":"job1","status":"cancelling"}`))
			}))
			defer server.Close()
			want := `{"id":"job1","status":"cancelling"}`
			switch tc.action {
			case "retry":
				want = `{"id":"job1","status":"queued"}`
			case "restart":
				want = `{"id":"job1","status":"restarting"}`
			case "requeue":
				want = `{"id":"job1","status":"requeuing"}`
			}
			if got := runCLI(t, "-a", server.URL, tc.action, "job1"); got != want+"\n" {
				t.Fatalf("expected controller response, got %q", got)
			}
		})
	}
}
