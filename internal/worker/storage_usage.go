package worker

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/safefs"
)

func (s *Server) handleStorage(w http.ResponseWriter, r *http.Request) {
	var req model.WorkerStorageRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid storage request")
		return
	}
	ctx := r.Context()
	owner := callerOwner(ctx)
	if owner != "" && len(req.External) != 0 {
		writeJSONError(w, http.StatusForbidden, "external scans require a managed worker")
		return
	}
	out := model.WorkerStorageResponse{
		Outputs:   make(map[string]model.StorageSize),
		Resources: []model.StorageResource{},
		Errors:    make(map[string]string),
	}
	seen := make(map[string]bool)
	for _, target := range req.Outputs {
		if ctx.Err() != nil {
			return
		}
		size, err := s.outputUsage(ctx, owner, target, seen)
		row := out.Outputs[target.JobID]
		row.Bytes += size
		if err != nil && row.Error == "" {
			row.Error = err.Error()
		}
		out.Outputs[target.JobID] = row
	}
	s.scanManaged(ctx, owner, req.ResourceRoot, &out)
	if len(req.External) > 0 && ctx.Err() == nil {
		s.scanExternal(ctx, req.ResourceRoot, req.External, &out)
	}
	if ctx.Err() != nil {
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) outputUsage(ctx context.Context, owner string, target model.StorageTarget, seen map[string]bool) (int64, error) {
	base, rel, err := s.outputLocation(owner, target.OutputDir, target.BatchID, target.JobName)
	if err != nil || seen[rel] {
		return 0, err
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	info, err := safefs.Inspect(root, rel)
	if err != nil || info == nil {
		return 0, err
	}
	size, err := safefs.Size(ctx, root, rel)
	if err == nil {
		seen[rel] = true
	}
	return size, err
}

func (s *Server) scanManaged(ctx context.Context, owner, configured string, out *model.WorkerStorageResponse) {
	root, err := s.openResources(owner, configured, false)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			out.Errors["project"], out.Errors["shared"] = err.Error(), err.Error()
		}
		return
	}
	defer root.Close()
	for _, scope := range []string{"project", "shared"} {
		name := scope
		if scope == "project" {
			name = "projects"
		}
		dir, err := resourceSubdir(root, name, false)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err == nil {
			if scope == "project" {
				err = scanProjectResources(ctx, dir, out)
			} else {
				err = scanResourceItems(ctx, dir, "shared", "", out)
			}
			dir.Close()
		}
		if err != nil {
			out.Errors[scope] = err.Error()
		}
	}
}

func scanResourceItems(ctx context.Context, dir *os.Root, scope, project string, out *model.WorkerStorageResponse) error {
	items, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		return err
	}
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := item.Name()
		if strings.HasPrefix(name, ".tarmac-upload-") || item.Type()&os.ModeSymlink != 0 {
			continue
		}
		row := model.StorageResource{Scope: scope, Project: project, Name: name, IsDir: item.IsDir()}
		row.Bytes, err = safefs.Size(ctx, dir, name)
		if err != nil {
			row.Error = err.Error()
		}
		out.Resources = append(out.Resources, row)
	}
	return nil
}

func scanProjectResources(ctx context.Context, dir *os.Root, out *model.WorkerStorageResponse) error {
	projects, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		return err
	}
	for _, proj := range projects {
		if err := ctx.Err(); err != nil {
			return err
		}
		projName := proj.Name()
		if strings.HasPrefix(projName, ".tarmac-upload-") || proj.Type()&os.ModeSymlink != 0 ||
			!proj.IsDir() || !model.ValidProjectName(projName) {
			continue
		}
		projDir, err := dir.OpenRoot(projName)
		if err != nil {
			out.Resources = append(out.Resources, model.StorageResource{
				Scope: "project", Project: projName, Name: projName, IsDir: true,
				StorageSize: model.StorageSize{Error: err.Error()},
			})
			continue
		}
		err = scanResourceItems(ctx, projDir, "project", projName, out)
		projDir.Close()
		if err != nil && ctx.Err() != nil {
			return err
		}
		if err != nil {
			out.Resources = append(out.Resources, model.StorageResource{
				Scope: "project", Project: projName, Name: projName, IsDir: true,
				StorageSize: model.StorageSize{Error: err.Error()},
			})
		}
	}
	return nil
}

func (s *Server) scanExternal(ctx context.Context, configured string, refs []model.ExternalResource, out *model.WorkerStorageResponse) {
	managed, err := s.resourcePath("", configured)
	if err == nil {
		managed, err = s.workspacePath("", managed)
	}
	base, baseErr := filepath.EvalSymlinks(s.cfg.DataDir)
	if err != nil || baseErr != nil {
		out.Errors["external"] = "cannot verify managed storage boundaries"
		return
	}
	type location struct {
		path string
		row  model.StorageResource
	}
	var targets []location
	for _, ref := range refs {
		if ctx.Err() != nil {
			return
		}
		row := model.StorageResource{Scope: "external", Project: ref.Project, Name: ref.Name}
		if !model.ValidExternalPath(ref.Path) {
			row.Error = "invalid external path"
		} else if p, err := filepath.EvalSymlinks(ref.Path); err != nil {
			row.Error = err.Error()
		} else if workspacesOverlap(p, managed) || workspacesOverlap(p, base) {
			row.Error = "overlaps managed storage"
		} else {
			targets = append(targets, location{p, row})
			continue
		}
		out.Resources = append(out.Resources, row)
	}
	sort.SliceStable(targets, func(i, j int) bool { return targets[i].path < targets[j].path })
	seen := make(map[string]bool)
	for _, target := range targets {
		if ctx.Err() != nil {
			return
		}
		p, row := target.path, target.row
		for ancestor := p; ; ancestor = filepath.Dir(ancestor) {
			if seen[ancestor] {
				row.Error = "overlaps another external resource"
				break
			}
			if filepath.Dir(ancestor) == ancestor {
				break
			}
		}
		if row.Error == "" {
			seen[p] = true
			row.Bytes, row.IsDir, err = externalUsage(ctx, p)
			if err != nil {
				row.Error = err.Error()
			}
		}
		out.Resources = append(out.Resources, row)
	}
}

func externalUsage(ctx context.Context, p string) (int64, bool, error) {
	info, err := os.Lstat(p)
	if err != nil {
		return 0, false, err
	}
	if info.Mode().IsRegular() {
		return info.Size(), false, nil
	}
	if !info.IsDir() {
		return 0, false, errors.New("expected a regular file or directory")
	}
	root, err := os.OpenRoot(p)
	if err != nil {
		return 0, true, err
	}
	defer root.Close()
	size, err := safefs.Size(ctx, root, ".")
	return size, true, err
}
