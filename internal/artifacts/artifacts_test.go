package artifacts

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestWalkChecksListedPaths(t *testing.T) {
	for _, entry := range []model.WorkerFileEntry{
		{Name: "..", Path: "artifacts/..", IsDir: true},
		{Name: "a/b", Path: "artifacts/a/b"},
		{Name: "score", Path: "other/score"},
		{Name: "results", Path: "artifacts", IsDir: true},
	} {
		err := Walk([]model.WorkerFileEntry{entry}, func(string) (*model.WorkerFilesListResponse, error) {
			t.Fatal("followed invalid directory")
			return nil, nil
		}, func(string, model.WorkerFileEntry) error {
			t.Fatal("accepted invalid file")
			return nil
		})
		if err == nil {
			t.Fatalf("expected error for %+v", entry)
		}
	}
}

func TestCreateConfinesNestedPaths(t *testing.T) {
	dst, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dst, "results")); err != nil {
		t.Skip(err)
	}
	if f, err := Create(dst, "results/score.txt"); err == nil {
		f.Close()
		t.Fatal("created file outside destination")
	}
}
