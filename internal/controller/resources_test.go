package controller

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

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
