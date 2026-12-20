package cli

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func resourceFailure(t *testing.T, addr string, args ...string) {
	t.Helper()
	var out, stderr bytes.Buffer
	if Run(append([]string{"-a", addr, "resource"}, args...), &out, &stderr) == 0 || out.Len() != 0 || stderr.Len() == 0 {
		t.Fatalf("resource %q should have failed: stdout=%q stderr=%q", args, out.String(), stderr.String())
	}
}

func TestResourceScopeAndRemoval(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile(".tarmac.toml", []byte("project = 'my model'"), 0600); err != nil {
		t.Fatal(err)
	}
	const listing = `{"entries":[{"name":"data","is_dir":true,"token":"skip"},{"name":"a + b","size":4096,"token":"v1+/="}]}`
	var deleted atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if r.URL.Path == "/api/nodes/gpu/resources/external" {
			fmt.Fprint(w, `{"entries":[{"project":"reference-only","name":"data","path":"/mnt/data"}]}`)
			return
		}
		if r.URL.Path != "/api/nodes/gpu/resources" {
			t.Errorf("bad path %s", r.URL)
		}
		switch r.Method + " " + query.Get("scope") {
		case "GET projects":
			fmt.Fprint(w, `{"entries":[{"name":"my-model","is_dir":true}]}`)
			return
		case "GET project":
			if query.Get("project") != "my-model" || query.Get("path") != "set/v1" {
				t.Errorf("bad project query %s", r.URL)
			}
			fmt.Fprint(w, listing)
			return
		case "DELETE project":
			if query.Get("project") != "my-model" || query.Get("path") != "set/v1/a + b" || query.Get("token") != "v1+/=" {
				t.Errorf("bad deletion %s", r.URL)
			}
			deleted.Add(1)
		case "PUT shared":
			if query.Get("path") != "cache" || query.Has("project") || query.Get("mkdir") != "1" {
				t.Errorf("bad shared mkdir %s", r.URL)
			}
		case "PUT project":
			if query.Get("path") != "" || query.Get("project") != "new" || query.Get("mkdir") != "1" {
				t.Errorf("bad project mkdir %s", r.URL)
			}
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
		}
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer server.Close()
	run := func(args ...string) string {
		return runCLI(t, append([]string{"-a", server.URL, "resource"}, args...)...)
	}
	if got := run("projects", "--node", "gpu", "-t"); !strings.Contains(got, "my-model/") || !strings.Contains(got, "reference-only/") || strings.Contains(got, "1970") {
		t.Fatal(got)
	}
	if got := run("ls", "--node", "gpu", "set/v1"); strings.TrimSpace(got) != listing {
		t.Fatal(got)
	}
	if got := run("ls", "--node", "gpu", "-t", "set/v1"); !strings.Contains(got, "4 KB") {
		t.Fatal(got)
	}
	run("mkdir", "--node", "gpu", "--shared", "cache")
	run("mkdir", "--node", "gpu", "--project", "new")
	run("rm", "--node", "gpu", "--yes", "set/v1/a + b")
	resourceFailure(t, server.URL, "rm", "--node", "gpu", "--yes", "set/v1/missing")
	if deleted.Load() != 1 {
		t.Fatalf("deletes = %d", deleted.Load())
	}
}

func TestResourcePut(t *testing.T) {
	src := filepath.Join(t.TempDir(), "dataset")
	if err := os.MkdirAll(filepath.Join(src, "empty"), 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(src, "test.bin")
	data := bytes.Repeat([]byte{0, 1, 2, 255}, 32768)
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	var uploads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return
		}
		if r.Method != "PUT" || q.Get("scope") != "shared" {
			t.Errorf("unexpected %s %s", r.Method, r.URL)
		}
		switch q.Get("path") {
		case "dataset":
			if q.Get("tar") != "1" {
				t.Error("missing tar flag")
			}
			tr := tar.NewReader(bytes.NewReader(body))
			if h, err := tr.Next(); err != nil || h.Name != "empty" || h.Typeflag != tar.TypeDir {
				t.Errorf("bad directory %v %v", h, err)
			}
			if h, err := tr.Next(); err != nil || h.Name != "test.bin" || h.Typeflag != tar.TypeReg {
				t.Errorf("bad file %v %v", h, err)
			}
			if got, err := io.ReadAll(tr); err != nil || !bytes.Equal(got, data) {
				t.Error("file mismatch")
			}
			if _, err := tr.Next(); err != io.EOF {
				t.Errorf("tar end: %v", err)
			}
		case "save/v1":
			if q.Has("tar") || !bytes.Equal(body, data) {
				t.Error("raw upload mismatch")
			}
		default:
			t.Errorf("unexpected upload %s", r.URL)
		}
		uploads.Add(1)
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer server.Close()
	runCLI(t, "resource", "put", "-a", server.URL, "--node", "gpu", "--shared", src)
	runCLI(t, "resource", "put", "-a", server.URL, "--node", "gpu", "--shared", file, "save/v1")
	if uploads.Load() != 2 {
		t.Fatal("expected one request per upload")
	}
	link := filepath.Join(src, "zz-link")
	if err := os.Symlink(file, link); err != nil {
		t.Skip(err)
	}
	resourceFailure(t, server.URL, "put", "--node", "gpu", "--shared", link)
	resourceFailure(t, server.URL, "put", "--node", "gpu", "--shared", src)
	server.Close()
	if uploads.Load() != 2 {
		t.Fatal("symlink or partial directory was published")
	}
}

func TestResourceGet(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "file")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != "GET" || q.Get("download") != "1" || q.Get("project") != "p" {
			t.Errorf("bad request %s", r.URL)
		}
		switch q.Get("path") {
		case "truncated":
			w.Header().Set("Content-Length", "100")
		case "created":
			if err := os.WriteFile(dest, []byte("existing"), 0600); err != nil {
				t.Error(err)
			}
		case "folder/file":
		default:
			t.Errorf("unexpected path %s", r.URL)
		}
		fmt.Fprint(w, "download")
	}))
	defer server.Close()
	args := []string{"get", "--node", "gpu", "--project", "p"}
	resourceFailure(t, server.URL, append(args, "truncated", dest)...)
	if items, err := os.ReadDir(dir); err != nil || len(items) != 0 {
		t.Fatalf("partial download %v %v", items, err)
	}
	resourceFailure(t, server.URL, append(args, "created", dest)...)
	resourceFailure(t, server.URL, append(args, "folder/file", dest)...)
	if data, err := os.ReadFile(dest); err != nil || string(data) != "existing" {
		t.Fatalf("overwritten file: %s %v", data, err)
	}
	if err := os.Remove(dest); err != nil {
		t.Fatal(err)
	}
	out := runCLI(t, "-a", server.URL, "resource", "get", "--node", "gpu", "--project", "p", "folder/file", dir)
	if data, err := os.ReadFile(dest); err != nil || string(data) != "download" || !json.Valid([]byte(out)) {
		t.Fatalf("download: %q %s %v", out, data, err)
	}
}

func TestResourceValidation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s", r.URL)
	}))
	defer server.Close()
	for _, args := range [][]string{
		{"ls"}, {"ls", "--node", "gpu", "--shared", "--project", "p"},
		{"rm", "--node", "gpu", "--project", "", "--yes", "x"},
		{"projects", "--node", "gpu", "--shared"}, {"mkdir", "--node", "gpu", "--shared"},
		{"rm", "--node", "gpu", "x"}, {"rm", "--node", "gpu", "--yes", "x", "y"},
		{"rm", "--node", "gpu", "--yes", "."}, {"rm", "--node", "gpu", "--yes", "../x"},
		{"get", "--node", "gpu", "/x"}, {"ls", "--node", "gpu", "--project", "../x"},
		{"add", "--node", "gpu", "name"}, {"add", "--node", "gpu", "a/b", "/x"},
		{"add", "--node", "gpu", "name", "relative"}, {"unlink", "--node", "gpu", "a/b"},
		{"ls", "--node", "gpu", "--all"}, {"ls", "--node", "gpu", "--paths", "-t"},
		{"ls", "--node", "gpu", "--external", "--all", "--shared"},
		{"ls", "--node", "gpu", "--external", "--all", "--project", "x"},
		{"ls", "--node", "gpu", "--external", "--all", "--paths"},
		{"ls", "--node", "gpu", "--external", "--sizes"},
		{"ls", "--node", "gpu", "--external", "subdir"},
		{"path", "--node", "gpu"}, {"path", "--node", "gpu", "a", "b"},
		{"path", "--node", "gpu", "a/b"}, {"path", "--node", "gpu", "."},
		{"path", "--node", "gpu", "--shared", "--project", "demo", "a"},
	} {
		resourceFailure(t, server.URL, args...)
	}
}

func TestResourceRoundTrip(t *testing.T) {
	addr := startCLIEnv(t)
	root := t.TempDir()
	runCLI(t, "-a", addr, "node", "add", "--id", "cache", "--kind", "local", "--work-root", t.TempDir(), "--data-dir", t.TempDir(), "--resource-root", root)
	runCLI(t, "-a", addr, "node", "start", "cache")
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "model.bin"), []byte("weights"), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(action string, args ...string) string {
		return runCLI(t, append([]string{"-a", addr, "resource", action, "--node", "cache", "--project", "demo"}, args...)...)
	}
	run("mkdir")
	run("put", src, "dataset")
	if data, err := os.ReadFile(filepath.Join(root, "projects", "demo", "dataset", "model.bin")); err != nil || string(data) != "weights" {
		t.Fatalf("unexpected node file %q %v", data, err)
	}
	if got := run("ls", "-t", "dataset"); !strings.Contains(got, "model.bin") {
		t.Fatal(got)
	}
	if got := run("ls", "--sizes"); !strings.Contains(got, `"size":7`) {
		t.Fatalf("unexpected directory size: %s", got)
	}
	var paths map[string]string
	if err := json.Unmarshal([]byte(run("ls", "--paths", "--query", "MODEL", "dataset")), &paths); err != nil {
		t.Fatal(err)
	}
	nodePath, err := filepath.EvalSymlinks(paths["model.bin"])
	expected, errExpected := filepath.EvalSymlinks(filepath.Join(root, "projects", "demo", "dataset", "model.bin"))
	if err != nil || errExpected != nil || nodePath != expected {
		t.Fatalf("invalid managed paths: %v %v", paths, err)
	}
	dst := filepath.Join(t.TempDir(), "copy")
	run("get", "dataset/model.bin", dst)
	if data, err := os.ReadFile(dst); err != nil || string(data) != "weights" {
		t.Fatalf("unexpected downloaded file %q %v", data, err)
	}
	run("rm", "--yes", "dataset")
	if got := run("ls", "-t"); strings.Contains(got, "dataset") {
		t.Fatal(got)
	}
}

func TestResolveResourcePaths(t *testing.T) {
	remote, local, err := resolveResourcePaths("put", []string{"weights.pt"}, false, false)
	if err != nil || remote != "weights.pt" || !filepath.IsAbs(local) {
		t.Fatalf("put default remote: remote=%q local=%q err=%v", remote, local, err)
	}
	remote, local, err = resolveResourcePaths("put", []string{"weights.pt", "ckpts/best.pt"}, false, false)
	if err != nil || remote != "ckpts/best.pt" || !filepath.IsAbs(local) {
		t.Fatalf("put explicit remote: remote=%q local=%q err=%v", remote, local, err)
	}
	remote, local, err = resolveResourcePaths("get", []string{"ckpts/best.pt", "out"}, false, false)
	if err != nil || remote != "ckpts/best.pt" || local != "out" {
		t.Fatalf("get: remote=%q local=%q err=%v", remote, local, err)
	}
	if _, _, err := resolveResourcePaths("rm", []string{"ds"}, false, false); err == nil {
		t.Fatal("rm without --yes should fail")
	}
	if _, _, err := resolveResourcePaths("mkdir", nil, true, false); err == nil {
		t.Fatal("shared mkdir without path should fail")
	}
	if _, _, err := resolveResourcePaths("ls", []string{"../escape"}, false, false); err == nil {
		t.Fatal("invalid relative path should fail")
	}
}
