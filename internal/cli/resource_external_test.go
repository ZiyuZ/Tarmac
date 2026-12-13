package cli

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestResourceExternalEdits(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile(".tarmac.toml", []byte("project = 'demo'"), 0600); err != nil {
		t.Fatal(err)
	}
	addr := startCLIEnv(t)
	run := func(action string, args ...string) string {
		return strings.TrimSpace(runCLI(t, append([]string{"-a", addr, "resource", action, "--node", "local"}, args...)...))
	}
	run("add", "run", "/mnt/data v1")
	run("add", "--shared", "run", "/mnt/shared")
	resourceFailure(t, addr, "add", "--node", "local", "run", "/mnt/duplicate")
	resourceFailure(t, addr, "add", "--node", "local", "--replace", "missing", "/mnt/x")
	if got := run("ls", "--external", "--project", "demo", "--paths"); got != `{"run":"/mnt/data v1"}` {
		t.Fatal(got)
	}
	run("add", "--project", "demo", "--replace", "run", "/mnt/data-v2")
	if got := run("ls", "--external", "--shared", "--paths"); got != `{"run":"/mnt/shared"}` {
		t.Fatal(got)
	}
	if got := run("unlink", "--shared", "-t", "run"); !strings.Contains(got, "Unlinked run") {
		t.Fatal(got)
	}
	resourceFailure(t, addr, "unlink", "--node", "local", "--shared", "run")
	if got := run("ls", "--external", "--shared", "--paths"); got != "{}" {
		t.Fatal(got)
	}
	if got := run("ls", "--external", "--paths"); got != `{"run":"/mnt/data-v2"}` {
		t.Fatal(got)
	}
}

func TestResourceSearch(t *testing.T) {
	const base = "/api/nodes/gpu/resources"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Errorf("unexpected method %s", r.Method)
		}
		switch r.RequestURI {
		case base + "/external":
			fmt.Fprint(w, `{"entries":[{"project":"","name":"LLM","path":"/mnt/Common"},{"project":"exp","name":"LLM","path":"/data/Models"}]}`)
		case base + "/external?project=":
			fmt.Fprint(w, `{"entries":[{"project":"","name":"LLM","path":"/mnt/Common"}]}`)
		case base + "/external?project=exp":
			fmt.Fprint(w, `{"entries":[{"project":"exp","name":"LLM","path":"/data/Models","token":"hidden"},{"project":"exp","name":"other","path":"/data/other"}]}`)
		case base + "?path=foo&scope=shared":
			fmt.Fprint(w, `{"entries":[{"name":"v1","path":"/Shared/Foo/V1"},{"name":"v2","path":"/Shared/Foo/V2"}]}`)
		default:
			t.Errorf("unexpected URL %s", r.RequestURI)
		}
	}))
	defer server.Close()
	run := func(args ...string) string {
		return strings.TrimSpace(runCLI(t, append([]string{"-a", server.URL, "resource", "ls", "--node", "gpu"}, args...)...))
	}
	if got := run("--external", "--all", "--query", "llm", "-t"); !strings.Contains(got, "shared") || !strings.Contains(got, "project/exp") || !strings.Contains(got, "/data/Models") {
		t.Fatal(got)
	}
	if got := run("--external", "--all", "--query", "COMMON"); !strings.Contains(got, "/mnt/Common") || strings.Contains(got, "/data/Models") {
		t.Fatal(got)
	}
	if got := run("--external", "--shared", "--paths"); got != `{"LLM":"/mnt/Common"}` {
		t.Fatal(got)
	}
	if got := run("--external", "--project", "exp", "--query", "model", "--paths"); got != `{"LLM":"/data/Models"}` {
		t.Fatal(got)
	}
	if got := run("--shared", "--query", "FOO/v2", "--paths", "foo"); got != `{"v2":"/Shared/Foo/V2"}` {
		t.Fatal(got)
	}
	if got := run("--shared", "--query", "missing", "foo"); got != `{"entries":[]}` {
		t.Fatal(got)
	}
}
