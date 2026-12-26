package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

func TestEditJob(t *testing.T) {
	abs, err := filepath.Abs("project path")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"workspace", []string{"--work-dir", "project path", "--clean", "--inject-python", "--collect", "*.pt,*.png", "--after", "a,b", "--after", "c", "j"}, fmt.Sprintf(`{"work_dir":%q,"clean_workspace":true,"inject_python":true,"collect_glob":"*.pt,*.png","depends_on":["a","b","c"]}`, abs)},
		{"clear workspace", []string{"-w", "", "--clean=false", "--inject-python=false", "--collect=", "--after=", "j"}, `{"work_dir":"","clean_workspace":false,"inject_python":false,"collect_glob":"","depends_on":[]}`},
		{"zero retries", []string{"-r", "0", "j"}, `{"max_retries":0}`},
		{"clear dependencies only", []string{"--after=", "j"}, `{"depends_on":[]}`},
		{"placement", []string{"--node", "gpu", "--gpus", "2", "--min-vram", "8192", "--min-disk", "40", "--require", "a, b", "--require", "c", "j"}, `{"node":"gpu","gpus":2,"min_vram_mb":8192,"min_disk_gb":40,"require_tags":["a","b","c"]}`},
		{"clear", []string{"--node", "", "-g", "0", "--min-disk", "0", "--require=", "j"}, `{"node":"","gpus":0,"min_disk_gb":0,"require_tags":[]}`},
		{"argv", []string{"j", "--", "python", "a b.py", "--gpus", "2", "--", ""}, `{"command":["python","a b.py","--gpus","2","--",""]}`},
		{"environment", []string{"--env", "A=first", "--env", "B=", "--unset-env", "DELETE", "--unset-env", "A", "--env", "A=secret,with==", "--env", "TEMP=x", "--unset-env", "TEMP", "j"}, `{"env":{"KEEP":"secret","A":"secret,with==","B":""}}`},
		{"text", []string{"-t", "--unset-env", "KEEP", "--unset-env", "DELETE", "j"}, `{"env":{}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var want map[string]any
			if err := json.Unmarshal([]byte(tc.want), &want); err != nil {
				t.Fatal(err)
			}
			needsGet := tc.name == "environment" || tc.name == "text"
			if needsGet {
				want["expected_status"] = "failed"
				want["expected_revision"] = 4.0
				want["expected_attempt"] = 2.0
			}
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.RequestURI != "/api/jobs/j" {
					t.Errorf("wrong path %s", r.RequestURI)
				}
				n := calls.Add(1)
				if needsGet && n == 1 {
					if r.Method != "GET" {
						t.Errorf("expected GET, got %s", r.Method)
					}
					fmt.Fprint(w, `{"id":"j","status":"failed","config_revision":4,"attempt":2,"env":{"KEEP":"secret","DELETE":"old"}}`)
					return
				}
				var patch map[string]any
				if err := json.NewDecoder(r.Body).Decode(&patch); err != nil || !reflect.DeepEqual(patch, want) || r.Method != "PATCH" {
					t.Errorf("got %s %v, want PATCH %v (%v)", r.Method, patch, want, err)
				}
				fmt.Fprint(w, `{"id":"j","config_revision":5,"status":"queued","attempt":2,"command":["secret"],"env":{"TOKEN":"secret"}}`)
			}))
			defer server.Close()
			out := runCLI(t, append([]string{"-a", server.URL, "edit"}, tc.args...)...)
			wantCalls := int32(1)
			if needsGet {
				wantCalls = 2
			}
			if calls.Load() != wantCalls || strings.Contains(out, "secret") {
				t.Fatalf("unexpected edit output %q (calls=%d)", out, calls.Load())
			}
			if tc.name == "text" {
				if !strings.Contains(out, "revision 5") {
					t.Fatal(out)
				}
			} else {
				var summary map[string]any
				if err := json.Unmarshal([]byte(out), &summary); err != nil || !reflect.DeepEqual(summary, map[string]any{"id": "j", "config_revision": 5.0, "status": "queued", "attempt": 2.0}) {
					t.Fatalf("invalid summary %q", out)
				}
			}
		})
	}
}

func TestEditConflictingRevision(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method == "GET" {
			fmt.Fprint(w, `{"id":"j","config_revision":1,"attempt":0}`)
			return
		}
		var patch map[string]any
		if err := json.NewDecoder(r.Body).Decode(&patch); err != nil || patch["expected_attempt"] != 0.0 || patch["expected_revision"] != 1.0 || !reflect.DeepEqual(patch["env"], map[string]any{"A": "new"}) {
			t.Errorf("unexpected request: %v %v", patch, err)
		}
		http.Error(w, `{"error":"revision changed","env":{"KEY":"secret"}}`, http.StatusConflict)
	}))
	defer server.Close()
	var out, stderr bytes.Buffer
	if Run([]string{"edit", "-a", server.URL, "--env", "A=new", "j"}, &out, &stderr) == 0 || calls.Load() != 2 || out.Len() > 0 || !strings.Contains(stderr.String(), "409: revision changed") || strings.Contains(stderr.String(), "secret") {
		t.Fatalf("conflict: out=%q stderr=%q calls=%d", out.String(), stderr.String(), calls.Load())
	}
}

func TestEditValidation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.RequestURI)
	}))
	defer server.Close()
	for _, args := range [][]string{
		{"edit"}, {"edit", "j"}, {"edit", "--node", "gpu"}, {"edit", "j", "--"}, {"edit", "j", "--", ""},
		{"edit", "--retries", "-1", "j"},
		{"edit", "--work-dir", " ", "j"},
		{"edit", "--batch", "--notify-self", "--clean=false", "b"},
		{"edit", "--batch", "--notify-self", "--after=", "b"},
		{"edit", "--batch", "--notify-self", "-w", "", "b"},
		{"run", "--env", "secret", "--", "true"},
		{"edit", "--notify", "orca:secret", "j"},
		{"edit", "--batch", "b"}, {"edit", "--batch", "--notify", " ", "b"},
		{"edit", "--batch", "--notify-self", "--notify", "orca:secret", "b"},
		{"edit", "--batch", "--notify-self", "--retries", "0", "b"},
		{"edit", "--batch", "--notify-self", "--env", "KEY=secret", "b"},
		{"edit", "--batch", "--notify-self", "b", "--", "true"},
		{"edit", "--batch", "--notify", " ", "--notify-on", "smart", "b"},
		{"edit", "-g", "-1", "j"}, {"edit", "--min-vram", "-2", "j"}, {"edit", "--min-disk", "-1", "j"},
		{"edit", "j", "--node", "new"}, {"edit", "--env", "secret", "j"}, {"edit", "--env", "=secret", "j"},
		{"edit", "--unset-env", "K=secret", "j"}, {"history"}, {"history", "a", "b"},
	} {
		var out, stderr bytes.Buffer
		if Run(append([]string{"-a", server.URL}, args...), &out, &stderr) == 0 || out.Len() > 0 || stderr.Len() == 0 || strings.Contains(stderr.String(), "secret") {
			t.Errorf("invalid args %q: out=%q stderr=%q", args, out.String(), stderr.String())
		}
	}
}

func TestJobHistory(t *testing.T) {
	const history = `[{"revision":2,"created_at":1700000000,"attempts":[],"config":{"env":{"TOKEN":"secret"}}},{"revision":1,"created_at":1699999999,"attempts":[1,2],"config":{"command":["secret"]}}]`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.RequestURI != "/api/jobs/j/revisions" {
			t.Errorf("unexpected %s %s", r.Method, r.RequestURI)
		}
		fmt.Fprintln(w, history)
	}))
	defer server.Close()
	if got := runCLI(t, "history", "-a", server.URL, "j"); strings.Contains(got, "secret") || !strings.Contains(got, `"attempts":[1,2]`) {
		t.Fatalf("unexpected history summary %s", got)
	}
	if got := runCLI(t, "history", "--full", "-a", server.URL, "j"); strings.TrimSpace(got) != history {
		t.Fatalf("unexpected history %s", got)
	}
	if got := runCLI(t, "-a", server.URL, "history", "-t", "j"); strings.Contains(got, "secret") || !strings.Contains(got, "1, 2") {
		t.Fatalf("unexpected summary %s", got)
	}
}
