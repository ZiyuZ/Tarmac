// Package safefs provides os.Root-confined file operations, artifact walking,
// and shared filesystem helpers.
package safefs

import (
	"crypto/rand"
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

// WriteConfined publishes a complete file beneath dest only after write and
// Close succeed. Link preserves the no-overwrite guarantee for resource downloads.
func WriteConfined(dest, rel string, replace bool, write func(io.Writer) (int64, error)) (int64, error) {
	name, err := filepath.Localize(rel)
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return 0, err
	}
	root, err := os.OpenRoot(dest)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	dir := filepath.Dir(name)
	if err := root.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}
	tmp := filepath.Join(dir, ".tarmac-download-"+rand.Text())
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	defer root.Remove(tmp)
	n, err := write(f)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return 0, err
	}
	if replace {
		return n, root.Rename(tmp, name)
	}
	return n, root.Link(tmp, name)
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
