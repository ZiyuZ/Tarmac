package safefs

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestInspectProcessAndConfinedCreate(t *testing.T) {
	base := t.TempDir()
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	// CreateConfined writes nested files safely and blocks traversal.
	f, err := CreateConfined(base, "batch1/job1/result.txt")
	if err != nil {
		t.Fatalf("CreateConfined: %v", err)
	}
	_, _ = f.WriteString("hello")
	_ = f.Close()
	if _, err := CreateConfined(base, "../escape.txt"); err == nil {
		t.Fatal("expected traversal error")
	}

	root, err := os.OpenRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	// Refuses symlinks along managed storage paths.
	if err := os.Symlink(outside, filepath.Join(base, "batch1", "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := Inspect(root, filepath.Join("batch1", "link", "secret.txt")); err == nil {
		t.Fatal("expected symlink refusal")
	}

	// Dry run measures without deleting; real run deletes and prunes empty parent.
	n, err := Process(context.Background(), root, filepath.Join("batch1", "job1"), true)
	if err != nil || n != 5 {
		t.Fatalf("dry Process: size=%d err=%v", n, err)
	}
	if _, err := os.Stat(filepath.Join(base, "batch1", "job1", "result.txt")); err != nil {
		t.Fatalf("dry run deleted file: %v", err)
	}
	n, err = Process(context.Background(), root, filepath.Join("batch1", "job1"), false)
	if err != nil || n != 5 {
		t.Fatalf("real Process: size=%d err=%v", n, err)
	}
	if err := os.Remove(filepath.Join(base, "batch1", "link")); err != nil {
		t.Fatal(err)
	}
	if err := RemoveEmptyParent(root, filepath.Join("batch1", "job1")); err != nil {
		t.Fatalf("RemoveEmptyParent: %v", err)
	}
	if _, err := os.Stat(filepath.Join(base, "batch1")); !os.IsNotExist(err) {
		t.Fatalf("expected batch1 removed, err=%v", err)
	}
}

func TestWalkArtifactsRejectsInvalidNames(t *testing.T) {
	err := WalkArtifacts([]model.WorkerFileEntry{{Name: "../evil", Path: "artifacts/../evil"}}, nil, func(string, model.WorkerFileEntry) error {
		return nil
	})
	if err == nil {
		t.Fatal("expected invalid artifact name error")
	}
}
