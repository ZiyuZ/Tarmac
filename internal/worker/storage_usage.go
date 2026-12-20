package worker

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/purgefs"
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
	if err := s.checkStorage(owner, req.StorageID); err != nil {
		writeJSONError(w, http.StatusConflict, err.Error())
		return
	}
	out := model.WorkerStorageResponse{Outputs: make(map[string]model.StorageSize), Resources: []model.StorageResource{}, Errors: make(map[string]string)}
	seen := make(map[string]bool)
	for _, target := range req.Outputs {
		if ctx.Err() != nil {
			return
		}
		size, err := s.outputUsage(ctx, owner, req.StorageID, target, seen)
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
	if err := s.checkStorage(owner, req.StorageID); err != nil {
		writeJSONError(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) outputUsage(ctx context.Context, owner, storageID string, target model.StorageTarget, seen map[string]bool) (int64, error) {
	if target.StorageID != "" && target.StorageID != storageID {
		return 0, errors.New("output belongs to different storage")
	}
	if len(target.ExecutionIDs) == 0 || slices.Contains(target.ExecutionIDs, "") {
		return 0, errors.New("missing execution identity")
	}
	base, rel, err := s.outputLocation(owner, target.OutputDir, target.BatchID, target.JobName)
	if err != nil || seen[rel] {
		return 0, err
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	info, err := purgefs.Inspect(root, rel)
	if err != nil {
		return 0, err
	}
	if info == nil {
		if target.StorageID == "" {
			return 0, errors.New("missing output without verified storage")
		}
		return 0, nil
	}
	dir, err := root.OpenRoot(rel)
	if err != nil {
		return 0, err
	}
	defer dir.Close()
	size, _, err := measureOutput(ctx, dir, target.ExecutionIDs, target.StorageID != "")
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
			err = scanResourceDir(ctx, dir, scope, out)
			dir.Close()
		}
		if err != nil {
			out.Errors[scope] = err.Error()
		}
	}
}

func scanResourceDir(ctx context.Context, dir *os.Root, scope string, out *model.WorkerStorageResponse) error {
	if scope == "project" {
		return scanProjectResources(ctx, dir, out)
	}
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
		row := model.StorageResource{Scope: scope, Name: name, IsDir: item.IsDir()}
		row.Bytes, err = purgefs.Size(ctx, dir, name)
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
		items, err := fs.ReadDir(projDir.FS(), ".")
		if err != nil {
			projDir.Close()
			out.Resources = append(out.Resources, model.StorageResource{
				Scope: "project", Project: projName, Name: projName, IsDir: true,
				StorageSize: model.StorageSize{Error: err.Error()},
			})
			continue
		}
		for _, item := range items {
			if err := ctx.Err(); err != nil {
				projDir.Close()
				return err
			}
			name := item.Name()
			if strings.HasPrefix(name, ".tarmac-upload-") || item.Type()&os.ModeSymlink != 0 {
				continue
			}
			row := model.StorageResource{Scope: "project", Project: projName, Name: name, IsDir: item.IsDir()}
			row.Bytes, err = purgefs.Size(ctx, projDir, name)
			if err != nil {
				row.Error = err.Error()
			}
			out.Resources = append(out.Resources, row)
		}
		projDir.Close()
	}
	return nil
}

// Resolve only the registered roots. Do not follow links encountered while
// walking a dataset. Parents precede their descendants so a nested registration
// can never inflate the total, regardless of registration order.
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
		} else if path, err := filepath.EvalSymlinks(ref.Path); err != nil {
			row.Error = err.Error()
		} else if workspacesOverlap(path, managed) || workspacesOverlap(path, base) {
			row.Error = "overlaps managed storage"
		} else {
			targets = append(targets, location{path, row})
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
		path, row := target.path, target.row
		for ancestor := path; ; ancestor = filepath.Dir(ancestor) {
			if seen[ancestor] {
				row.Error = "overlaps another external resource"
				break
			}
			if filepath.Dir(ancestor) == ancestor {
				break
			}
		}
		if row.Error == "" {
			seen[path] = true
			row.Bytes, row.IsDir, err = externalUsage(ctx, path)
			if err != nil {
				row.Error = err.Error()
			}
		}
		out.Resources = append(out.Resources, row)
	}
}

func externalUsage(ctx context.Context, path string) (int64, bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return 0, false, err
	}
	if info.Mode().IsRegular() {
		return info.Size(), false, nil
	}
	if !info.IsDir() {
		return 0, false, errors.New("expected a regular file or directory")
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return 0, true, err
	}
	defer root.Close()
	size, err := purgefs.Size(ctx, root, ".")
	return size, true, err
}
