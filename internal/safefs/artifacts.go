// Package safefs provides os.Root-confined file operations, artifact walking,
// and shared filesystem helpers.
package safefs

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

type ListFunc func(dir string) (*model.WorkerFilesListResponse, error)

// WalkArtifacts visits files relative to the artifacts directory. A nil list
// keeps the fallback output-directory listing flat.
func WalkArtifacts(entries []model.WorkerFileEntry, list ListFunc, visit func(string, model.WorkerFileEntry) error) error {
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

// CreateConfined creates a file inside dest at relative path rel, refusing
// symlink escapes along intermediate directories.
func CreateConfined(dest, rel string) (*os.File, error) {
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

// FileSHA256Hex returns the lowercase hex SHA-256 digest of a file.
func FileSHA256Hex(filePath string) (string, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
