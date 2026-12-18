package controller

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestResourceRootValidation(t *testing.T) {
	for _, dir := range []string{"jobs", "data/jobs/files", "artifacts/tmp", "workspaces", "owners/alice", "../cache", ".", "~/../cache", "/"} {
		if _, err := resourceRoot(model.NodeKindSSH, "", &dir); !errors.Is(err, model.ErrInvalidInput) {
			t.Errorf("accepted unsafe root %q: %v", dir, err)
		}
	}
	for _, dir := range []string{"~/cache", "/mnt/data"} {
		if _, err := resourceRoot(model.NodeKindDirect, dir, nil); !errors.Is(err, model.ErrInvalidInput) {
			t.Errorf("retained managed path on direct node: %q", dir)
		}
		if root, err := resourceRoot(model.NodeKindSSH, "", &dir); err != nil || root != dir {
			t.Errorf("managed node directory %q: %v", root, err)
		}
	}
	dir := "cache/data/"
	root, err := resourceRoot(model.NodeKindDirect, "", &dir)
	if err != nil || root != "cache/data" {
		t.Fatal(root, err)
	}
	if got, err := resourceRoot(model.NodeKindDirect, root, nil); err != nil || got != root {
		t.Fatal(got, err)
	}
	dir = ""
	if got, err := resourceRoot(model.NodeKindDirect, root, &dir); err != nil || got != "" {
		t.Fatal(got, err)
	}
}

func TestExternalResourcesOffline(t *testing.T) {
	env := setupTestController(t)
	if err := env.store.CreateNode(t.Context(), &model.Node{ID: "offline", Kind: model.NodeKindDirect}); err != nil {
		t.Fatal(err)
	}
	base := env.baseURL + "/api/nodes/offline/resources/external"
	send := func(method, query string, body any, want int) []byte {
		t.Helper()
		status, data := doJSONReq(t, method, base+query, body)
		if status != want {
			t.Fatalf("%s %s: want %d got %d %s", method, query, want, status, data)
		}
		return data
	}
	list := func(query string, want int) []model.ExternalResource {
		t.Helper()
		var response struct {
			Entries []model.ExternalResource `json:"entries"`
		}
		data := send("GET", query, nil, 200)
		if err := json.Unmarshal(data, &response); err != nil || response.Entries == nil || len(response.Entries) != want {
			t.Fatalf("list %s: %s", query, data)
		}
		return response.Entries
	}
	if code, _ := doJSONReq(t, "GET", env.baseURL+"/api/nodes/missing/resources/external", nil); code != 404 {
		t.Fatalf("missing node returned %d", code)
	}
	send("GET", "?project=../bad", nil, 400)
	send("PUT", "", map[string]string{"name": "data", "path": "/unspecified"}, 400)
	for _, p := range []string{"", "relative", "~/file", "/", "/bad\npath", "/mnt/../bad", "/mnt/.."} {
		send("PUT", "", model.ExternalResource{Name: "data", Path: p}, 400)
	}
	for _, name := range []string{"", "..", "shared/data", "bad\tname"} {
		send("PUT", "", model.ExternalResource{Name: name, Path: "/data"}, 400)
	}
	file := filepath.Join(t.TempDir(), "数据 1.csv")
	if err := os.WriteFile(file, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	ref := model.ExternalResource{Project: "vision", Name: "data", Path: file}
	send("PUT", "", ref, 200)
	send("PUT", "", ref, 409)
	send("PUT", "", model.ExternalResource{Name: "data", Path: "/mnt/elsewhere"}, 200)
	list("", 2)
	if shared := list("?project=", 1)[0]; shared.Project != "" || shared.Path != "/mnt/elsewhere" {
		t.Fatal(shared)
	}
	first := list("?project=vision", 1)[0]
	if first.Path != file || first.Token == "" {
		t.Fatal(first)
	}
	send("DELETE", "", ref, 400)
	updated := first
	updated.Path = "/mnt/remote"
	send("PUT", "", updated, 200)
	send("PUT", "", first, 409)
	send("DELETE", "", first, 409)
	current := list("?project=vision", 1)[0]
	if current.Path != updated.Path || current.Token == first.Token {
		t.Fatal(current)
	}
	current.Path = file
	send("PUT", "", current, 200)
	send("DELETE", "", list("?project=vision", 1)[0], 200)
	send("PUT", "", current, 409)
	list("?project=vision", 0)
	list("", 1)
	if data, err := os.ReadFile(file); err != nil || string(data) != "keep" {
		t.Fatalf("unlinked original file: %s %v", data, err)
	}
}

func TestPromoteJobOutputToResource(t *testing.T) {
	env := setupTestController(t)
	registerAndStartLocalNode(t, env)

	projectDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(projectDir, ".tarmac.toml"), []byte("project = 'vision'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, data := doJSONReq(t, "POST", env.baseURL+"/api/jobs", map[string]any{
		"batch_id": "prom", "name": "train", "work_dir": projectDir, "node": "local",
		"command":     []string{`mkdir -p "$TARMAC_OUTPUT_DIR/checkpoints/dir" && printf 'weights-v1' > "$TARMAC_OUTPUT_DIR/checkpoints/best.pt" && printf 'meta' > "$TARMAC_OUTPUT_DIR/checkpoints/dir/meta.json" && ln -s "$TARMAC_OUTPUT_DIR/checkpoints/best.pt" "$TARMAC_OUTPUT_DIR/checkpoints/link.pt"`},
		"max_retries": 0,
	})
	var job model.Job
	if code != 201 || json.Unmarshal(data, &job) != nil {
		t.Fatalf("submit: %d %s", code, data)
	}
	for deadline := time.Now().Add(6 * time.Second); time.Now().Before(deadline); time.Sleep(30 * time.Millisecond) {
		j, err := env.store.GetJob(t.Context(), job.ID)
		if err != nil {
			t.Fatal(err)
		}
		if j.Status == model.JobStatusSucceeded {
			goto promoted
		}
		if j.Status.IsTerminal() {
			t.Fatalf("job failed: %+v", j)
		}
	}
	t.Fatal("job did not finish")
promoted:

	// Promote single file to default project scope (inferred from job.WorkDir).
	code, data = doJSONReq(t, "POST", env.baseURL+"/api/jobs/"+job.ID+"/promote-resource", map[string]any{
		"source_path": "checkpoints/best.pt",
		"dest_path":   "base-ckpt.pt",
	})
	var resp model.PromoteResourceResponse
	if code != 200 || json.Unmarshal(data, &resp) != nil {
		t.Fatalf("promote file: %d %s", code, data)
	}
	if resp.Node != "local" || resp.Scope != "project" || resp.Project != "vision" || resp.Name != "base-ckpt.pt" || resp.IsDir || resp.SizeBytes != 10 {
		t.Fatalf("unexpected promote response: %+v", resp)
	}
	got, err := os.ReadFile(resp.Path)
	if err != nil || string(got) != "weights-v1" {
		t.Fatalf("promoted file content: %q %v", got, err)
	}

	// Duplicate destination must return 409 Conflict without overwriting.
	if code, body := doJSONReq(t, "POST", env.baseURL+"/api/jobs/"+job.ID+"/promote-resource", map[string]any{
		"source_path": "checkpoints/best.pt",
		"dest_path":   "base-ckpt.pt",
	}); code != 409 {
		t.Fatalf("expected 409 on duplicate promote, got %d %s", code, body)
	}

	// Symlink promotion must be rejected.
	if code, body := doJSONReq(t, "POST", env.baseURL+"/api/jobs/"+job.ID+"/promote-resource", map[string]any{
		"source_path": "checkpoints/link.pt",
		"dest_path":   "bad-link.pt",
	}); code != 400 {
		t.Fatalf("expected 400 on symlink promote, got %d %s", code, body)
	}

	// Promote directory to shared scope.
	code, data = doJSONReq(t, "POST", env.baseURL+"/api/jobs/"+job.ID+"/promote-resource", map[string]any{
		"source_path": "checkpoints/dir",
		"dest_path":   "shared-bundle",
		"scope":       "shared",
	})
	var dirResp model.PromoteResourceResponse
	if code != 200 || json.Unmarshal(data, &dirResp) != nil || !dirResp.IsDir || dirResp.Scope != "shared" || dirResp.SizeBytes != 4 {
		t.Fatalf("promote dir: %d %s %+v", code, data, dirResp)
	}
	if b, err := os.ReadFile(filepath.Join(dirResp.Path, "meta.json")); err != nil || string(b) != "meta" {
		t.Fatalf("promoted dir file: %q %v", b, err)
	}
}
