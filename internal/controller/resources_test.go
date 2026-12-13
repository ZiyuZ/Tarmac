package controller

import (
	"errors"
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
