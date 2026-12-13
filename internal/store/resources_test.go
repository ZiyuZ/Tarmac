package store

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestExternalResourcePersistence(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "resources.db")
	open := func() *Store {
		t.Helper()
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		return s
	}
	s := open()
	for _, id := range []string{"gpu", "other"} {
		if err := s.CreateNode(ctx, &model.Node{ID: id, Kind: model.NodeKindSSH, ResourceRoot: "/existing"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.Exec(dropExternalResources + "PRAGMA user_version = 12"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s = open()
	if node, err := s.GetNode(ctx, "gpu"); err != nil || node.ResourceRoot != "/existing" {
		t.Fatal(node, err)
	}
	for _, ref := range []model.ExternalResource{
		{Name: "images", Path: "/mnt/shared"},
		{Project: "vision", Name: "images", Path: "/mnt/vision"},
		{Project: "other", Name: "images", Path: "/mnt/other"},
	} {
		if err := s.SaveExternalResource(ctx, "gpu", ref); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	s = open()
	assertEnv := func(node, project, want string) {
		t.Helper()
		if env, err := s.ExternalResourceEnv(ctx, node, project); err != nil || env != want {
			t.Fatalf("env %s/%s: %s, %v", node, project, env, err)
		}
	}
	const expected = `{"images":"/mnt/vision","shared/images":"/mnt/shared"}`
	assertEnv("gpu", "vision", expected)
	assertEnv("gpu", "unknown", `{"shared/images":"/mnt/shared"}`)
	assertEnv("other", "vision", "{}")
	// A rejected update must not leave jobs unable to launch.
	project := "vision"
	refs, err := s.ListExternalResources(ctx, "gpu", &project)
	if err != nil || len(refs) != 1 {
		t.Fatal(refs, err)
	}
	ref := refs[0]
	ref.Path = "/" + strings.Repeat("a", 61*1024)
	if err := s.SaveExternalResource(ctx, "gpu", ref); !errors.Is(err, model.ErrInvalidInput) {
		t.Fatalf("oversized environment: %v", err)
	}
	assertEnv("gpu", "vision", expected)
	if err := s.DeleteNode(ctx, "gpu"); err != nil {
		t.Fatal(err)
	}
	if err := s.CreateNode(ctx, &model.Node{ID: "gpu", Kind: model.NodeKindLocal}); err != nil {
		t.Fatal(err)
	}
	assertEnv("gpu", "vision", "{}")
}
