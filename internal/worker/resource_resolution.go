package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func (s *Server) handleResolveResources(w http.ResponseWriter, r *http.Request) {
	var req model.ResolveResourcesRequest
	if json.NewDecoder(r.Body).Decode(&req) != nil || req.Project != "" && !model.ValidProjectName(req.Project) {
		writeJSONError(w, 400, "invalid resource query")
		return
	}
	owner := callerOwner(r.Context())
	if err := s.checkStorage(owner, req.StorageID); err != nil {
		writeJSONError(w, 409, err.Error())
		return
	}
	root, err := s.openResources(owner, req.ResourceRoot, false)
	if err == nil {
		defer root.Close()
	} else if !errors.Is(err, fs.ErrNotExist) {
		writeResourceError(w, err)
		return
	}
	entries, err := s.resolveResources(r.Context(), owner, root, req.Project, req.References, req.Sizes, nil)
	if err != nil {
		writeResourceError(w, err)
		return
	}
	writeJSON(w, 200, model.ResourceResolution{Entries: entries})
}

// CLI queries and job admission use exactly the same namespace. Only admission
// supplies env and creates the directories a job may write to.
func (s *Server) resolveResources(ctx context.Context, owner string, root *os.Root, project string, refs []model.ExternalResource, sizes bool, env map[string]string) ([]model.ResolvedResource, error) {
	visible := make(map[string]model.ResolvedResource)
	scopes := []string{""}
	if project != "" {
		scopes = append(scopes, project)
	}
	for _, scope := range scopes {
		rel, key := "shared", "TARMAC_RESOURCES_DIR"
		if scope != "" {
			rel, key = filepath.Join("projects", scope), "TARMAC_PROJECT_RESOURCES_DIR"
		}
		if root != nil {
			dir, err := resourceSubdir(root, rel, env != nil)
			if err == nil {
				if env != nil {
					env[key] = dir.Name()
				}
				items, err := s.resourceEntries(ctx, owner, dir, false, sizes)
				dir.Close()
				if err != nil {
					return nil, err
				}
				for _, item := range items {
					item.Token = ""
					visible[item.Name] = model.ResolvedResource{ResourceEntry: item, Project: scope, Kind: "managed"}
				}
			} else if env != nil || !errors.Is(err, fs.ErrNotExist) {
				return nil, err
			}
		}
		for _, ref := range refs {
			if ref.Project != scope {
				continue
			}
			if !model.ValidExternalName(ref.Name) || !model.ValidExternalPath(ref.Path) {
				return nil, model.ErrInvalidInput
			}
			if existing, ok := visible[ref.Name]; ok && existing.Project == scope {
				return nil, fmt.Errorf("%w: resource %q has multiple sources in %s; rename or unlink one", model.ErrConflict, ref.Name, rel)
			}
			visible[ref.Name] = model.ResolvedResource{
				ResourceEntry: model.ResourceEntry{Name: ref.Name, Path: ref.Path}, Project: scope, Kind: "reference",
			}
		}
	}
	entries := make([]model.ResolvedResource, 0, len(visible))
	for _, entry := range visible {
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
	return entries, nil
}
