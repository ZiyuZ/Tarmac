// Package artifacts preserves the same relative paths during collection and pull.
package artifacts

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

type ListFunc func(dir string) (*model.WorkerFilesListResponse, error)

// Walk visits files relative to the artifacts directory. A nil list keeps the
// fallback output-directory listing flat (never pull an entire workspace).
func Walk(entries []model.WorkerFileEntry, list ListFunc, visit func(string, model.WorkerFileEntry) error) error {
	var walk func(string, []model.WorkerFileEntry) error
	walk = func(dir string, entries []model.WorkerFileEntry) error {
		for _, entry := range entries {
			if entry.Name == "." || !filepath.IsLocal(entry.Name) || strings.ContainsAny(entry.Name, "/\\") {
				return fmt.Errorf("invalid artifact name %q", entry.Name)
			}
			rel := path.Join(dir, entry.Name)
			if list != nil && entry.Path != path.Join("artifacts", rel) {
				return fmt.Errorf("unexpected artifact path %q", entry.Path)
			}
			if entry.IsDir {
				if list == nil {
					continue
				}
				children, err := list(entry.Path)
				if err != nil {
					return err
				}
				if err := walk(rel, children.Entries); err != nil {
					return err
				}
			} else if err := visit(rel, entry); err != nil {
				return err
			}
		}
		return nil
	}
	return walk("", entries)
}

// Create confines writes even if a pre-existing subdirectory is a symlink.
func Create(dest, rel string) (*os.File, error) {
	name, err := filepath.Localize(rel)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dest)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if err := root.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return nil, err
	}
	return root.Create(name)
}
