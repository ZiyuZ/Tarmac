package cli

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResourceResolution(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile(".tarmac.toml", []byte("project = 'demo'"), 0600); err != nil {
		t.Fatal(err)
	}
	addr := startCLIEnv(t)
	run := func(action string, args ...string) string {
		t.Helper()
		return strings.TrimSpace(runCLI(t, append([]string{"-a", addr, "resource", action, "--node", "local"}, args...)...))
	}
	run("mkdir", "cache")
	run("add", "--project", "ref-only", "dataset", "/mnt/dataset")
	if got := run("projects", "-t"); !strings.Contains(got, "ref-only/") {
		t.Fatal(got)
	}
	run("add", "--shared", "base", "/mnt/Shared Model")
	run("add", "--shared", "data", "/mnt/common")
	run("add", "data", "/mnt/project")

	var paths map[string]string
	if err := json.Unmarshal([]byte(run("ls", "--paths")), &paths); err != nil {
		t.Fatal(err)
	}
	if len(paths) != 3 || paths["base"] != "/mnt/Shared Model" || paths["data"] != "/mnt/project" || !filepath.IsAbs(paths["cache"]) {
		t.Fatalf("unexpected project paths %v", paths)
	}
	if got := run("ls", "--shared", "--query", "DATA", "--paths"); got != `{"data":"/mnt/common"}` {
		t.Fatal(got)
	}
	if got := run("ls", "--project", "other", "--query", "data", "--paths"); got != `{"data":"/mnt/common"}` {
		t.Fatal(got)
	}
	if got := run("ls", "--query", "base", "-t"); !strings.Contains(got, "reference") || !strings.Contains(got, "shared") || strings.Contains(got, "0 B") {
		t.Fatal(got)
	}
	if got := run("path", "--shared", "-t", "data"); got != "/mnt/common" {
		t.Fatal(got)
	}
	if got := run("path", "-t", "base"); got != "/mnt/Shared Model" {
		t.Fatal(got)
	}
	for _, tc := range []struct{ name, project, kind string }{
		{"base", "", "reference"}, {"data", "demo", "reference"}, {"cache", "demo", "managed"},
	} {
		var got map[string]string
		want := map[string]string{"name": tc.name, "path": paths[tc.name], "project": tc.project, "kind": tc.kind}
		if err := json.Unmarshal([]byte(run("path", tc.name)), &got); err != nil || !maps.Equal(got, want) {
			t.Fatalf("resource path %s = %v, want %v (%v)", tc.name, got, want, err)
		}
	}
	resourceFailure(t, addr, "path", "--node", "local", "missing")
	resourceFailure(t, addr, "path", "--node", "local", "--shared", "cache")

	// Offline registrations remain discoverable, but cannot substitute for
	// resolving a live worker's complete namespace.
	runCLI(t, "-a", addr, "node", "stop", "local")
	resourceFailure(t, addr, "path", "--node", "local", "base")
	resourceFailure(t, addr, "ls", "--node", "local")
	if got := run("ls", "--external", "--paths"); got != `{"data":"/mnt/project"}` {
		t.Fatal(got)
	}
}
