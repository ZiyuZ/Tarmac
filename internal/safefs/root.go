package safefs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Inspect checks every path segment inside root and refuses symlinks along
// managed storage paths.
func Inspect(root *os.Root, name string) (fs.FileInfo, error) {
	if !filepath.IsLocal(name) || filepath.Clean(name) != name || name == "." {
		return nil, fmt.Errorf("unsafe storage path %q", name)
	}
	var info fs.FileInfo
	var err error
	p := ""
	for part := range strings.SplitSeq(name, string(filepath.Separator)) {
		p = filepath.Join(p, part)
		info, err = root.Lstat(p)
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("refusing symlink %s", p)
		}
	}
	return info, nil
}

// Size sums regular file bytes under name inside root.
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

// Process measures and (when dry is false) removes name inside root.
func Process(ctx context.Context, root *os.Root, name string, dry bool) (int64, error) {
	info, err := Inspect(root, name)
	if err != nil || info == nil {
		return 0, err
	}
	size, err := Size(ctx, root, name)
	if err != nil || dry {
		return size, err
	}
	return size, root.RemoveAll(name)
}

// RemoveEmptyParent prunes an empty per-batch container directory only.
func RemoveEmptyParent(root *os.Root, child string) error {
	parent := filepath.Dir(child)
	info, err := Inspect(root, parent)
	if err != nil || info == nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("expected batch directory: %s", parent)
	}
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
