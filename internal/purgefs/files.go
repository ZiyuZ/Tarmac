// Package purgefs confines preview and removal to managed storage.
package purgefs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Check every parent as well as the leaf. An in-root symlink could otherwise
// point to an unrelated job. Symlinks *inside* a job are unlinked as leaves.
func Inspect(root *os.Root, name string) (fs.FileInfo, error) {
	if !filepath.IsLocal(name) || filepath.Clean(name) != name || name == "." {
		return nil, fmt.Errorf("unsafe storage path %q", name)
	}
	var info fs.FileInfo
	var err error
	path := ""
	for part := range strings.SplitSeq(name, string(filepath.Separator)) {
		path = filepath.Join(path, part)
		info, err = root.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("refusing symlink %s", path)
		}
	}
	return info, nil
}

func Size(ctx context.Context, root *os.Root, name string) (int64, error) {
	var size int64
	err := fs.WalkDir(root.FS(), filepath.ToSlash(name), func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.Type().IsRegular() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			size += info.Size()
		}
		return nil
	})
	return size, err
}

// Process is idempotent so an interrupted purge can replay the same plan.
func Process(ctx context.Context, root *os.Root, name string, dry bool) (int64, error) {
	info, err := Inspect(root, name)
	if err != nil || info == nil {
		return 0, err
	}
	size, err := Size(ctx, root, name)
	if err != nil || dry {
		return size, err
	}
	if err := root.RemoveAll(name); err != nil {
		return size, err
	}
	if err := ConfirmAbsent(root, name); err != nil {
		return size, err
	}
	return size, nil
}

func ConfirmAbsent(root *os.Root, name string) error {
	info, err := Inspect(root, name)
	if err != nil {
		return err
	}
	if info != nil {
		return fmt.Errorf("storage still present: %s", name)
	}
	return nil
}

// RemoveEmptyParent prunes an empty per-batch container only. A sibling job
// (or unrecognized user file) must never be recursively removed here.
func RemoveEmptyParent(root *os.Root, child string) error {
	parent := filepath.Dir(child)
	info, err := Inspect(root, parent)
	if err != nil || info == nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("expected batch directory: %s", parent)
	}
	// A nonrecursive removal checks emptiness atomically. Only a missing or
	// nonempty batch directory is an expected reason for removal to fail.
	err = root.Remove(parent)
	if err == nil || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	entries, readErr := fs.ReadDir(root.FS(), filepath.ToSlash(parent))
	if readErr == nil && len(entries) > 0 {
		return nil
	}
	return err
}
