package worker

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/purgefs"
)

// Project names are logical namespaces. Only the configured base can be
// absolute, and an enrolled client always stays beneath its owner directory.
func (s *Server) resourcePath(owner, configured string) (string, error) {
	if configured == "" {
		configured = "resources"
	}
	if owner != "" && !model.ValidResourceSubtree(configured) {
		return "", errors.New("invalid owner-relative resource root")
	}
	if !filepath.IsAbs(configured) && !filepath.IsLocal(configured) {
		return "", errors.New("invalid resource root")
	}
	dir, err := s.resolveWorkerPath(owner, configured)
	if err != nil {
		return "", err
	}
	base := s.cfg.DataDir
	if owner != "" {
		base = filepath.Join(base, "owners", owner)
	}
	rel, err := filepath.Rel(base, dir)
	if err == nil && filepath.IsLocal(rel) {
		if !model.ValidResourceSubtree(filepath.ToSlash(rel)) {
			return "", errors.New("invalid resource directory or overlap with worker storage")
		}
	} else if owner != "" || workspacesOverlap(dir, base) {
		return "", errors.New("invalid resource root")
	}
	return dir, nil
}

// Check each component before creating directories or opening a scoped root.
// Every subsequent operation is relative to the resulting directory handle.
func resourceSubdir(base *os.Root, rel string, create bool) (*os.Root, error) {
	info, err := purgefs.Inspect(base, rel)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", model.ErrInvalidInput, err)
	}
	if info == nil && create {
		if err := base.MkdirAll(rel, 0755); err != nil {
			return nil, err
		}
	}
	return base.OpenRoot(rel)
}

func (s *Server) openResources(owner, configured string, create bool) (*os.Root, error) {
	dir, err := s.resourcePath(owner, configured)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", model.ErrInvalidInput, err)
	}
	if rel, err := filepath.Rel(s.cfg.DataDir, dir); err == nil && filepath.IsLocal(rel) {
		base, err := os.OpenRoot(s.cfg.DataDir)
		if err != nil {
			return nil, err
		}
		defer base.Close()
		return resourceSubdir(base, rel, create)
	}
	// A managed node may have a dedicated volume outside its data directory.
	if create {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return nil, err
		}
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	if resolved != dir && workspacesOverlap(resolved, s.cfg.DataDir) {
		return nil, errors.New("resource volume points inside worker storage")
	}
	return os.OpenRoot(resolved)
}

func (s *Server) prepareResources(owner string, req *model.WorkerExecRequest) error {
	if req.Project == "" {
		req.Project = "default"
	}
	if !model.ValidProjectName(req.Project) {
		return errors.New("invalid resource project")
	}
	root, err := s.openResources(owner, req.ResourceRoot, true)
	if err != nil {
		return err
	}
	defer root.Close()
	if workspacesOverlap(root.Name(), req.OutputDir) {
		return errors.New("resource root overlaps job output")
	}
	if req.Env == nil {
		req.Env = make(map[string]string)
	}
	for key, rel := range map[string]string{
		"TARMAC_PROJECT_RESOURCES_DIR": filepath.Join("projects", req.Project),
		"TARMAC_RESOURCES_DIR":         "shared",
	} {
		dir, err := resourceSubdir(root, rel, true)
		if err != nil {
			return err
		}
		req.Env[key] = dir.Name()
		dir.Close()
	}
	return nil
}
