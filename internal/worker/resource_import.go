package worker

import (
	"archive/tar"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// Stage next to the destination. No resource is visible until the full HTTP
// upload has arrived, and a failed transfer removes only its own staging data.
func (s *Server) importResource(root *os.Root, name string, body io.Reader, archive bool) error {
	parent := filepath.Dir(name)
	if parent != "." {
		dir, err := resourceSubdir(root, parent, true)
		if err != nil {
			return err
		}
		defer dir.Close()
		root = dir
	}
	dest := filepath.Base(name)
	id, err := generateRandomToken()
	if err != nil {
		return err
	}
	tmp := ".tarmac-upload-" + id
	if !archive {
		f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if err != nil {
			return err
		}
		defer root.Remove(tmp)
		_, err = io.Copy(f, body)
		if err = errors.Join(err, f.Close()); err != nil {
			return err
		}
		// Link publishes a completed file only if dest is still absent.
		return root.Link(tmp, dest)
	}
	if err := root.Mkdir(tmp, 0755); err != nil {
		return err
	}
	defer root.RemoveAll(tmp)
	stage, err := root.OpenRoot(tmp)
	if err != nil {
		return err
	}
	err = unpackResources(stage, body)
	if err = errors.Join(err, stage.Close()); err != nil {
		return err
	}
	s.publishMu.Lock()
	defer s.publishMu.Unlock()
	if _, err := root.Lstat(dest); !errors.Is(err, fs.ErrNotExist) {
		if err != nil {
			return err
		}
		return fs.ErrExist
	}
	return root.Rename(tmp, dest)
}

type uploadReader struct {
	io.Reader
	n int64
}

func (r *uploadReader) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	r.n += int64(n)
	return n, err
}

func unpackResources(root *os.Root, body io.Reader) error {
	stream := &uploadReader{Reader: body}
	tr := tar.NewReader(stream)
	for {
		before := stream.n
		h, err := tr.Next()
		if err == io.EOF {
			// archive/tar also returns EOF on a truncated header boundary.
			// The CLI finishes a successful upload with two zero blocks.
			if stream.n-before < 1024 {
				return fmt.Errorf("%w: incomplete directory upload", model.ErrInvalidInput)
			}
			// Propagate a cancelled stream even after the tar end marker.
			_, err = io.Copy(io.Discard, body)
			return err
		}
		if err != nil {
			return fmt.Errorf("%w: invalid directory upload: %v", model.ErrInvalidInput, err)
		}
		name := h.Name
		if h.Typeflag == tar.TypeDir {
			name = strings.TrimSuffix(name, "/")
		}
		if !model.ValidResourcePath(name) {
			return fmt.Errorf("%w: invalid directory entry", model.ErrInvalidInput)
		}
		name = filepath.FromSlash(name)
		switch h.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(name, 0755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := root.MkdirAll(filepath.Dir(name), 0755); err != nil {
				return err
			}
			f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
			if err != nil {
				return err
			}
			_, err = io.Copy(f, tr)
			if err = errors.Join(err, f.Close()); err != nil {
				return err
			}
		default:
			return fmt.Errorf("%w: directory uploads accept only regular files and directories", model.ErrInvalidInput)
		}
	}
}
