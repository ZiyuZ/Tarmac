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

// Stage next to the destination. No resource is visible until the full transfer
// completes, and a failed write removes only its own staging data.
func (s *Server) importResource(root *os.Root, name string, body io.Reader, archive bool) error {
	if !archive {
		_, err := s.publishResourceFile(root, name, ".tarmac-upload-", func(w io.Writer) (int64, error) {
			return io.Copy(w, body)
		})
		return err
	}
	_, err := s.publishResourceDir(root, name, ".tarmac-upload-", func(stage *os.Root) (int64, error) {
		return 0, unpackResources(stage, body)
	})
	return err
}

func prepareResourceDest(root *os.Root, name, tmpPrefix string) (destRoot *os.Root, cleanup func(), dest, tmp string, err error) {
	destRoot = root
	cleanup = func() {}
	if parent := filepath.Dir(name); parent != "." {
		dir, err := resourceSubdir(root, parent, true)
		if err != nil {
			return nil, nil, "", "", err
		}
		destRoot = dir
		cleanup = func() { _ = dir.Close() }
	}
	id, err := generateRandomToken()
	if err != nil {
		cleanup()
		return nil, nil, "", "", err
	}
	return destRoot, cleanup, filepath.Base(name), tmpPrefix + id, nil
}

func (s *Server) publishResourceFile(root *os.Root, name, tmpPrefix string, write func(io.Writer) (int64, error)) (int64, error) {
	destRoot, cleanup, dest, tmp, err := prepareResourceDest(root, name, tmpPrefix)
	if err != nil {
		return 0, err
	}
	defer cleanup()
	f, err := destRoot.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return 0, err
	}
	defer destRoot.Remove(tmp)
	n, err := write(f)
	if err = errors.Join(err, f.Close()); err != nil {
		return 0, err
	}
	// Link publishes a completed file only if dest is still absent.
	if err := destRoot.Link(tmp, dest); err != nil {
		return 0, err
	}
	return n, nil
}

func (s *Server) publishResourceDir(root *os.Root, name, tmpPrefix string, populate func(*os.Root) (int64, error)) (int64, error) {
	destRoot, cleanup, dest, tmp, err := prepareResourceDest(root, name, tmpPrefix)
	if err != nil {
		return 0, err
	}
	defer cleanup()
	if err := destRoot.Mkdir(tmp, 0o755); err != nil {
		return 0, err
	}
	defer destRoot.RemoveAll(tmp)
	stage, err := destRoot.OpenRoot(tmp)
	if err != nil {
		return 0, err
	}
	n, err := populate(stage)
	if err = errors.Join(err, stage.Close()); err != nil {
		return 0, err
	}
	s.publishMu.Lock()
	defer s.publishMu.Unlock()
	if _, err := destRoot.Lstat(dest); !errors.Is(err, fs.ErrNotExist) {
		if err != nil {
			return 0, err
		}
		return 0, fs.ErrExist
	}
	if err := destRoot.Rename(tmp, dest); err != nil {
		return 0, err
	}
	return n, nil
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
