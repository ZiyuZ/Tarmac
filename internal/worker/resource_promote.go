package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func (s *Server) handlePromoteResource(w http.ResponseWriter, r *http.Request) {
	if err := s.servePromoteResource(w, r); err != nil {
		writeResourceError(w, err)
	}
}

func (s *Server) servePromoteResource(w http.ResponseWriter, r *http.Request) error {
	var req model.PromoteResourceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return fmt.Errorf("%w: invalid json", model.ErrInvalidInput)
	}
	owner := callerOwner(r.Context())
	if err := s.checkStorage(owner, req.StorageID); err != nil {
		return fmt.Errorf("%w: %v", model.ErrConflict, err)
	}
	if !model.ValidResourcePath(req.SourcePath) || !model.ValidResourcePath(req.DestPath) || req.OutputDir == "" {
		return model.ErrInvalidInput
	}
	var rel string
	switch req.Scope {
	case "shared":
		if req.Project != "" {
			return model.ErrInvalidInput
		}
		rel = "shared"
	case "project":
		if !model.ValidProjectName(req.Project) {
			return fmt.Errorf("%w: invalid project name", model.ErrInvalidInput)
		}
		rel = filepath.Join("projects", req.Project)
	default:
		return fmt.Errorf("%w: invalid resource scope", model.ErrInvalidInput)
	}

	outDir, err := s.resolveWorkerPath(owner, req.OutputDir)
	if err != nil {
		return fmt.Errorf("%w: invalid output_dir: %v", model.ErrInvalidInput, err)
	}
	srcRoot, err := os.OpenRoot(outDir)
	if err != nil {
		return err
	}
	defer srcRoot.Close()

	srcRel := filepath.FromSlash(req.SourcePath)
	info, err := srcRoot.Lstat(srcRel)
	if err != nil {
		return err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("%w: symlinks cannot be promoted", model.ErrInvalidInput)
	}
	if !info.Mode().IsRegular() && !info.IsDir() {
		return fmt.Errorf("%w: only regular files and directories can be promoted", model.ErrInvalidInput)
	}

	s.resourceMu.RLock()
	defer s.resourceMu.RUnlock()

	base, err := s.openResources(owner, req.ResourceRoot, true)
	if err != nil {
		return err
	}
	defer base.Close()

	scopeRoot, err := resourceSubdir(base, rel, true)
	if err != nil {
		return err
	}
	defer scopeRoot.Close()

	destRel := filepath.FromSlash(req.DestPath)
	destRoot := scopeRoot
	if parent := filepath.Dir(destRel); parent != "." {
		dir, err := resourceSubdir(scopeRoot, parent, true)
		if err != nil {
			return err
		}
		defer dir.Close()
		destRoot = dir
	}
	destName := filepath.Base(destRel)
	id, err := generateRandomToken()
	if err != nil {
		return err
	}
	tmp := ".tarmac-promote-" + id

	var sizeBytes int64
	if info.Mode().IsRegular() {
		sizeBytes, err = promoteRegularFile(r.Context(), srcRoot, srcRel, destRoot, tmp, destName)
	} else {
		sizeBytes, err = s.promoteDirectory(r.Context(), srcRoot, srcRel, destRoot, tmp, destName)
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, model.PromoteResourceResponse{
		Scope:     req.Scope,
		Project:   req.Project,
		Name:      req.DestPath,
		Path:      filepath.Join(scopeRoot.Name(), destRel),
		IsDir:     info.IsDir(),
		SizeBytes: sizeBytes,
	})
	return nil
}

func promoteRegularFile(ctx context.Context, srcRoot *os.Root, srcRel string, destRoot *os.Root, tmp, dest string) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	in, err := srcRoot.Open(srcRel)
	if err != nil {
		return 0, err
	}
	defer in.Close()

	out, err := destRoot.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return 0, err
	}
	defer destRoot.Remove(tmp)

	n, err := io.Copy(out, in)
	if err = errors.Join(err, out.Close()); err != nil {
		return 0, err
	}
	if err := destRoot.Link(tmp, dest); err != nil {
		return 0, err
	}
	return n, nil
}

func (s *Server) promoteDirectory(ctx context.Context, srcRoot *os.Root, srcRel string, destRoot *os.Root, tmp, dest string) (int64, error) {
	srcSub, err := srcRoot.OpenRoot(srcRel)
	if err != nil {
		return 0, err
	}
	defer srcSub.Close()

	if err := destRoot.Mkdir(tmp, 0o755); err != nil {
		return 0, err
	}
	defer destRoot.RemoveAll(tmp)

	stage, err := destRoot.OpenRoot(tmp)
	if err != nil {
		return 0, err
	}
	total, copyErr := copyRootTree(ctx, srcSub, stage, ".")
	if err := errors.Join(copyErr, stage.Close()); err != nil {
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
	return total, nil
}

func copyRootTree(ctx context.Context, src, dst *os.Root, rel string) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	dir, err := src.Open(rel)
	if err != nil {
		return 0, err
	}
	entries, err := dir.ReadDir(-1)
	dir.Close()
	if err != nil {
		return 0, err
	}
	var total int64
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		name := entry.Name()
		childRel := name
		if rel != "." {
			childRel = filepath.Join(rel, name)
		}
		info, err := src.Lstat(childRel)
		if err != nil {
			return 0, err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return 0, fmt.Errorf("%w: symlinks cannot be promoted (%s)", model.ErrInvalidInput, filepath.ToSlash(childRel))
		}
		if info.IsDir() {
			if err := dst.Mkdir(childRel, 0o755); err != nil {
				return 0, err
			}
			sub, err := copyRootTree(ctx, src, dst, childRel)
			if err != nil {
				return 0, err
			}
			total += sub
			continue
		}
		if !info.Mode().IsRegular() {
			return 0, fmt.Errorf("%w: unsupported file type (%s)", model.ErrInvalidInput, filepath.ToSlash(childRel))
		}
		in, err := src.Open(childRel)
		if err != nil {
			return 0, err
		}
		out, err := dst.OpenFile(childRel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			in.Close()
			return 0, err
		}
		n, copyErr := io.Copy(out, in)
		closeErr := errors.Join(in.Close(), out.Close())
		if err := errors.Join(copyErr, closeErr); err != nil {
			return 0, err
		}
		total += n
	}
	return total, nil
}
