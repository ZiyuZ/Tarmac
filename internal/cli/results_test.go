package cli

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestResultCommands(t *testing.T) {
	const response = `{"job_id":"a","config":{"id":9007199254740993}}`
	for _, tc := range []struct {
		args []string
		uri  string
	}{
		{[]string{"result", "--full", "--objective", "eval/quality", "--goal", "max", "a"}, "/api/results/a?goal=max&objective=eval%2Fquality"},
		{[]string{"compare", "--full", "--baseline", "b", "a", "b"}, "/api/compare?baseline=b&id=a&id=b"},
		{[]string{"compare", "--full", "batch"}, "/api/compare?id=batch"},
		{[]string{"diagnose", "a"}, "/api/jobs/a/diagnose"},
	} {
		t.Run(tc.uri, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.RequestURI != tc.uri {
					t.Errorf("unexpected %s %s", r.Method, r.RequestURI)
				}
				fmt.Fprintln(w, response)
			}))
			defer server.Close()
			args := append([]string{"-a", server.URL}, tc.args...)
			if got := runCLI(t, args...); got != response && got != response+"\n" {
				t.Fatalf("raw response changed: %q", got)
			}
		})
	}
}
