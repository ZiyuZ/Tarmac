package controller

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestResolveResourceScopes(t *testing.T) {
	env := setupTestController(t)
	registerAndStartLocalNode(t, env)
	url := env.baseURL + "/api/nodes/local/resources"
	managed := filepath.Join(env.workerDir, "resources")
	purgeFile(t, filepath.Join(managed, "shared", "train"), "shared")
	purgeFile(t, filepath.Join(managed, "projects", "vision", "labels"), "project")
	purgeFile(t, filepath.Join(managed, "projects", "vision", "features", "v1"), "data")
	send := func(method, suffix string, body any, want int) []byte {
		t.Helper()
		code, data := doJSONReq(t, method, url+suffix, body)
		if code != want {
			t.Fatalf("%s %s: %d %s", method, suffix, code, data)
		}
		return data
	}
	register := func(project, name string, want int) {
		t.Helper()
		send("PUT", "/external", model.ExternalResource{Project: project, Name: name, Path: "/outside/" + name}, want)
	}
	register("vision", "train", 200)
	register("vision", "labels", 409)
	register("", "labels", 200)
	register("", "common", 200)
	register("other", "private", 200)
	send("PUT", "?scope=shared&path=common/child&mkdir=1", nil, 409)
	send("GET", "/resolve?project=../other", nil, 400)
	list := func(q string) map[string]model.ResolvedResource {
		t.Helper()
		var result model.ResourceResolution
		if err := json.Unmarshal(send("GET", "/resolve"+q, nil, 200), &result); err != nil {
			t.Fatal(err)
		}
		out := map[string]model.ResolvedResource{}
		for _, r := range result.Entries {
			if r.Token != "" || out[r.Name].Name != "" {
				t.Fatal(r)
			}
			out[r.Name] = r
		}
		return out
	}
	entries := list("?project=vision&sizes=1")
	if len(entries) != 4 || entries["train"].Path != "/outside/train" || entries["train"].Kind != "reference" ||
		entries["labels"].Kind != "managed" || entries["labels"].Project != "vision" || entries["features"].Size != 4 || entries["common"].Project != "" {
		t.Fatal(entries)
	}
	shared := list("")
	if len(shared) != 3 || shared["train"].Kind != "managed" || shared["labels"].Kind != "reference" {
		t.Fatal(shared)
	}
	// A file created directly on the worker can conflict even if the original
	// registration succeeded. Never silently switch the source.
	purgeFile(t, filepath.Join(managed, "projects", "vision", "train"), "new")
	send("GET", "/resolve?project=vision", nil, 409)
}

func TestDeleteRegisteredSource(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux worker")
	}
	env := setupTestController(t)
	registerAndStartLocalNode(t, env)
	url := env.baseURL + "/api/nodes/local/resources/external"
	ctx := t.Context()
	dir := filepath.Join(t.TempDir(), "dataset")
	file := filepath.Join(dir, "input")
	purgeFile(t, file, "one")
	register := func(name, path string) model.ExternalResource {
		t.Helper()
		ref := model.ExternalResource{Name: name, Path: path, Project: "vision"}
		if err := env.store.SaveExternalResource(ctx, "local", ref); err != nil {
			t.Fatal(err)
		}
		refs, err := env.store.ListExternalResources(ctx, "local", nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range refs {
			if r.Name == name {
				return r
			}
		}
		t.Fatal("not registered")
		return ref
	}
	preview := func(ref model.ExternalResource, want int) string {
		t.Helper()
		status, data := doJSONReq(t, "POST", url+"/delete-preview", ref)
		if status != want {
			t.Fatalf("preview: %d %s", status, data)
		}
		if want != 200 {
			return ""
		}
		var result model.DeleteSourceResponse
		if json.Unmarshal(data, &result) != nil || result.SourceToken == "" || result.Removed {
			t.Fatal(string(data))
		}
		return result.SourceToken
	}
	remove := func(ref model.ExternalResource, sourceToken string, want int) {
		t.Helper()
		status, data := doJSONReq(t, "DELETE", url+"?delete_source=1", map[string]string{"name": ref.Name, "project": ref.Project, "path": ref.Path, "token": ref.Token, "source_token": sourceToken})
		if status != want {
			t.Fatalf("delete: %d %s", status, data)
		}
	}
	ref := register("data", file)
	fake := ref
	fake.Path = dir
	preview(fake, 409)
	remove(ref, "", 400)
	token := preview(ref, 200)
	purgeFile(t, file, "changed")
	remove(ref, token, 409)
	token = preview(ref, 200)
	alias := register("directory", dir)
	remove(ref, token, 409)
	preview(alias, 409)
	if data, err := os.ReadFile(file); err != nil || string(data) != "changed" {
		t.Fatal("stale or overlapping delete touched files")
	}
	if err := env.store.UnlinkExternalResource(ctx, "local", ref); err != nil {
		t.Fatal(err)
	}
	remove(alias, preview(alias, 200), 200)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if refs, err := env.store.ListExternalResources(ctx, "local", nil); err != nil || len(refs) != 0 {
		t.Fatal(refs, err)
	}
	purgeFile(t, file, "again")
	ref = register("file", file)
	token = preview(ref, 200)
	if err := env.store.SaveExternalResource(ctx, "local", ref); err != nil {
		t.Fatal(err)
	}
	remove(ref, token, 409)
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
}
