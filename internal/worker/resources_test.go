package worker

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestResourceIsolationAndManualRemoval(t *testing.T) {
	base := t.TempDir()
	s, err := NewServer(Config{DataDir: base, Token: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	client, err := s.clients.enroll("alice", false)
	if err != nil {
		t.Fatal(err)
	}
	send := func(method, query string, r io.Reader, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/resources?storage_id="+s.storageID("alice")+"&"+query, r)
		req.Header.Set("Authorization", "Bearer "+client.Token)
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s: want %d got %d: %s", method, query, status, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	const project = "scope=project&project=vision"
	const file = project + "&path=dataset/train.txt"
	const shared = "scope=shared&path=common"
	send("PUT", file, strings.NewReader("original"), 200)
	send("PUT", file, strings.NewReader("duplicate"), 409)
	send("PUT", shared, strings.NewReader("shared"), 200)
	send("GET", "scope=project&project=other&path=dataset/train.txt&download=1", nil, 404)
	if got := send("GET", file+"&download=1", nil, 200); got != "original" {
		t.Fatal(got)
	}
	for _, name := range []string{".", "..", "../outside", "/absolute", "a/../../b", "a//b", `..\outside`, ".tarmac-upload-tmp"} {
		send("PUT", project+"&path="+url.QueryEscape(name), nil, 400)
	}
	send("PUT", file+"&root=/tmp/escape", nil, 400)
	send("PUT", file+"&root=../other", nil, 400)
	send("PUT", file+"&root=data/jobs", nil, 400)
	send("DELETE", project, nil, 400)
	send("DELETE", "scope=projects&path=vision", nil, 400)
	send("DELETE", file, nil, 409)
	send("GET", "scope=project&project=..", nil, 400)
	root := filepath.Join(base, "owners", "alice", "resources", "projects", "vision")
	if err := os.Symlink(base, filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	send("PUT", project+"&path=alias/outside", nil, 400)
	send("GET", project+"&path=alias", nil, 400)
	send("DELETE", project+"&path=alias", nil, 400)
	readToken := func(query string) string {
		t.Helper()
		data := send("GET", query, nil, 200)
		var list model.ResourceList
		if json.Unmarshal([]byte(data), &list) != nil || len(list.Entries) != 1 || list.Entries[0].Token == "" {
			t.Fatal(data)
		}
		return list.Entries[0].Token
	}
	token := readToken(project + "&path=dataset")
	if err := os.WriteFile(filepath.Join(root, "dataset", "train.txt"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	send("DELETE", file+"&token="+token, nil, 409)
	const gazeFile = project + "&path=gaze_cache/item.bin"
	send("PUT", gazeFile, strings.NewReader("gaze"), 200)
	// Running job using dataset via env/command blocks deleting dataset,
	// but allows deleting an unrelated sibling resource in the same project.
	s.execs["running"] = &execution{owner: "alice", req: model.WorkerExecRequest{
		JobID:   "j-dora",
		Project: "vision",
		Command: []string{"python", "train.py", "--data", "$TARMAC_PROJECT_RESOURCES_DIR/dataset"},
		Env:     map[string]string{"HOME": base},
	}}
	var projectList model.ResourceList
	if err := json.Unmarshal([]byte(send("GET", project, nil, 200)), &projectList); err != nil {
		t.Fatal(err)
	}
	tokens := map[string]string{}
	for _, entry := range projectList.Entries {
		tokens[entry.Name] = entry.Token
	}
	send("DELETE", project+"&path=dataset&token="+tokens["dataset"], nil, 409)
	send("DELETE", project+"&path=gaze_cache&token="+tokens["gaze_cache"], nil, 200)
	if _, err := os.Stat(filepath.Join(root, "gaze_cache")); !os.IsNotExist(err) {
		t.Fatalf("unrelated sibling resource not removed: %v", err)
	}
	// Shared resource referenced explicitly is blocked; unrelated shared resource is allowed.
	send("PUT", "scope=shared&path=other_shared", strings.NewReader("other"), 200)
	s.execs["running"].req.Command = []string{"python", "train.py", "--shared", "${TARMAC_RESOURCES_DIR}/common"}
	var sharedList model.ResourceList
	if err := json.Unmarshal([]byte(send("GET", "scope=shared", nil, 200)), &sharedList); err != nil {
		t.Fatal(err)
	}
	sharedTokens := map[string]string{}
	for _, entry := range sharedList.Entries {
		sharedTokens[entry.Name] = entry.Token
	}
	send("DELETE", shared+"&token="+sharedTokens["common"], nil, 409)
	send("DELETE", "scope=shared&path=other_shared&token="+sharedTokens["other_shared"], nil, 200)
	send("DELETE", project+"&path=dataset&token="+tokens["dataset"], nil, 200)
	if _, err := os.Stat(filepath.Join(root, "dataset")); !os.IsNotExist(err) {
		t.Fatalf("directory not removed: %v", err)
	}
	if got := send("GET", shared+"&download=1", nil, 200); got != "shared" {
		t.Fatal(got)
	}
}

func TestResourceDirectoryImportRejectsPartialAndUnsafeEntries(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	s := &Server{}
	if err := s.importResource(root, "partial", bytes.NewReader(nil), true); err == nil {
		t.Fatal("published an empty stream without a tar end marker")
	}
	for _, entry := range []tar.Header{
		{Name: "../escape", Typeflag: tar.TypeReg},
		{Name: "link", Typeflag: tar.TypeSymlink, Linkname: "/tmp"},
		{Name: "link", Typeflag: tar.TypeLink, Linkname: "first"},
		{Name: "first", Typeflag: tar.TypeReg},
		{Name: "missing-data", Typeflag: tar.TypeReg, Size: 11},
	} {
		var buf bytes.Buffer
		tw := tar.NewWriter(&buf)
		if err := tw.WriteHeader(&tar.Header{Name: "first", Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if err := tw.WriteHeader(&entry); err != nil {
			t.Fatal(err)
		}
		if entry.Size == 0 {
			if err := tw.Close(); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.importResource(root, "dataset", &buf, true); err == nil {
			t.Fatalf("published invalid entry %+v", entry)
		}
		if files, err := os.ReadDir(root.Name()); err != nil || len(files) != 0 {
			t.Fatalf("partial upload left behind: %v %v", files, err)
		}
	}
}

func TestResourceStorageSurvivesWorkspaceResetAndJobPurge(t *testing.T) {
	base := t.TempDir()
	s, err := NewServer(Config{DataDir: base, Token: "test"})
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(base, "jobs", "batch", "train")
	req := model.WorkerExecRequest{Project: "vision", ResourceRoot: "datasets", OutputDir: output, Env: map[string]string{"TARMAC_PROJECT_RESOURCES_DIR": "wrong"}}
	if err := s.prepareResources(t.Context(), "", &req); err != nil {
		t.Fatal(err)
	}
	dir := req.Env["TARMAC_PROJECT_RESOURCES_DIR"]
	if dir != filepath.Join(base, "datasets", "projects", "vision") || req.Env["TARMAC_RESOURCES_DIR"] != filepath.Join(base, "datasets", "shared") {
		t.Fatal(req.Env)
	}
	if err := os.WriteFile(filepath.Join(dir, "keep"), []byte("persist"), 0600); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(model.SyncPlanRequest{DestDir: dir, ResourceRoot: req.ResourceRoot, Reset: true})
	if code := workspaceRequest(s, "POST", "/sync/plan", bytes.NewReader(body)); code != 409 {
		t.Fatalf("reset: %d", code)
	}
	if err := os.MkdirAll(output, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(output, executionMarker), []byte("exec"), 0600); err != nil {
		t.Fatal(err)
	}
	body, _ = json.Marshal(model.WorkerPurgeRequest{StorageID: s.storageID(""), BatchID: "batch", JobName: "train", OutputDir: output, ExecutionIDs: []string{"exec"}})
	if code := workspaceRequest(s, "POST", "/purge", bytes.NewReader(body)); code != 200 {
		t.Fatalf("purge: %d", code)
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatal("output survived purge")
	}
	req.ResourceRoot = t.TempDir()
	if err := s.prepareResources(t.Context(), "", &req); err != nil || req.Env["TARMAC_PROJECT_RESOURCES_DIR"] == dir {
		t.Fatal(req.Env, err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "keep")); err != nil || string(data) != "persist" {
		t.Fatal(string(data), err)
	}
}

func TestParseResourceRequest(t *testing.T) {
	valid := []struct {
		name   string
		method string
		target string
		wantOp resourceOp
		wantRe string
	}{
		{"list projects", http.MethodGet, "/resources?scope=projects", resOpList, "projects"},
		{"list shared", http.MethodGet, "/resources?scope=shared&path=ds", resOpList, "shared"},
		{"download file", http.MethodGet, "/resources?scope=project&project=demo&path=a/b&download=1", resOpDownload, filepath.Join("projects", "demo")},
		{"mkdir project root", http.MethodPut, "/resources?scope=project&project=demo&mkdir=1", resOpMkdir, filepath.Join("projects", "demo")},
		{"put tar", http.MethodPut, "/resources?scope=shared&path=ds&tar=1", resOpPut, "shared"},
		{"delete file", http.MethodDelete, "/resources?scope=shared&path=ds&token=abc", resOpDelete, "shared"},
	}
	for _, tc := range valid {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.target, nil)
			got, err := parseResourceRequest(req)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.op != tc.wantOp || got.rel != tc.wantRe {
				t.Fatalf("got op=%d rel=%q, want op=%d rel=%q", got.op, got.rel, tc.wantOp, tc.wantRe)
			}
		})
	}

	invalid := []struct {
		name   string
		method string
		target string
	}{
		{"unsupported method", http.MethodPost, "/resources?scope=shared&path=a"},
		{"download without path", http.MethodGet, "/resources?scope=shared&download=1"},
		{"download on put", http.MethodPut, "/resources?scope=shared&path=a&download=1"},
		{"mkdir and tar", http.MethodPut, "/resources?scope=shared&path=a&mkdir=1&tar=1"},
		{"projects with path", http.MethodGet, "/resources?scope=projects&path=demo"},
		{"projects on put", http.MethodPut, "/resources?scope=projects&mkdir=1"},
		{"shared mkdir without path", http.MethodPut, "/resources?scope=shared&mkdir=1"},
		{"shared with project param", http.MethodGet, "/resources?scope=shared&project=demo"},
		{"invalid project name", http.MethodGet, "/resources?scope=project&project=../bad"},
		{"invalid path traversal", http.MethodGet, "/resources?scope=shared&path=../etc"},
		{"delete without path", http.MethodDelete, "/resources?scope=shared"},
		{"unknown scope", http.MethodGet, "/resources?scope=other"},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.target, nil)
			if _, err := parseResourceRequest(req); !errors.Is(err, model.ErrInvalidInput) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
		})
	}
}
