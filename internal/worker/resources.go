package worker

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/purgefs"
)

func (s *Server) handleResources(w http.ResponseWriter, r *http.Request) {
	if err := s.serveResources(w, r); err != nil {
		writeResourceError(w, err)
	}
}

func writeResourceError(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	switch {
	case errors.Is(err, model.ErrInvalidInput):
		code = http.StatusBadRequest
	case errors.Is(err, fs.ErrNotExist):
		code = http.StatusNotFound
	case errors.Is(err, model.ErrConflict), errors.Is(err, fs.ErrExist):
		code = http.StatusConflict
	case errors.Is(err, fs.ErrPermission):
		code = http.StatusForbidden
	}
	writeJSONError(w, code, err.Error())
}

func (s *Server) serveResources(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	owner := callerOwner(r.Context())
	if err := s.checkStorage(owner, q.Get("storage_id")); err != nil {
		return fmt.Errorf("%w: %v", model.ErrConflict, err)
	}
	scope, project, name := q.Get("scope"), q.Get("project"), q.Get("path")
	get, put, del := r.Method == "GET", r.Method == "PUT", r.Method == "DELETE"
	download, mkdir, archive := q.Get("download") == "1", q.Get("mkdir") == "1", q.Get("tar") == "1"
	if (!get && !put && !del) || (download && !get) || ((mkdir || archive) && !put) || (mkdir && archive) ||
		(name != "" && !model.ValidResourcePath(name)) || (name == "" && !get && !(mkdir && scope == "project")) ||
		(download && name == "") || (scope != "project" && project != "") {
		return model.ErrInvalidInput
	}
	var rel string
	switch scope {
	case "projects":
		if !get || name != "" {
			return model.ErrInvalidInput
		}
		rel = "projects"
	case "shared":
		rel = "shared"
	case "project":
		if !model.ValidProjectName(project) {
			return fmt.Errorf("%w: invalid project name", model.ErrInvalidInput)
		}
		rel = filepath.Join("projects", project)
	default:
		return fmt.Errorf("%w: invalid resource scope", model.ErrInvalidInput)
	}
	if del {
		if !s.resourceMu.TryLock() {
			return fmt.Errorf("%w: resource transfer in progress", model.ErrConflict)
		}
		defer s.resourceMu.Unlock()
		if s.resourcesBusy(owner, project) {
			return fmt.Errorf("%w: active jobs can still use these resources", model.ErrConflict)
		}
	} else if put || download {
		s.resourceMu.RLock()
		defer s.resourceMu.RUnlock()
	}
	base, err := s.openResources(owner, q.Get("root"), put)
	if err == nil {
		defer base.Close()
	}
	var root *os.Root
	if err == nil {
		root, err = resourceSubdir(base, rel, put)
	}
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) && get && name == "" {
			writeJSON(w, 200, model.ResourceList{Entries: []model.ResourceEntry{}})
			return nil
		}
		return err
	}
	defer root.Close()
	name = filepath.FromSlash(name)
	var info fs.FileInfo
	if name != "" {
		info, err = purgefs.Inspect(root, name)
		if err != nil {
			return fmt.Errorf("%w: %v", model.ErrInvalidInput, err)
		}
		if !put && info == nil {
			return fs.ErrNotExist
		}
		if put && info != nil {
			return fmt.Errorf("%w: resource already exists", model.ErrConflict)
		}
	}
	switch {
	case download:
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%w: expected a regular file", model.ErrInvalidInput)
		}
		f, err := root.Open(name)
		if err != nil {
			return err
		}
		defer f.Close()
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": info.Name()}))
		w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
		w.WriteHeader(http.StatusOK)
		if _, err := io.CopyN(w, f, info.Size()); err != nil {
			panic(http.ErrAbortHandler)
		}
		return nil
	case get:
		if name != "" {
			if !info.IsDir() {
				return fmt.Errorf("%w: expected a directory", model.ErrInvalidInput)
			}
			root, err = root.OpenRoot(name)
			if err != nil {
				return err
			}
			defer root.Close()
		}
		entries, err := s.resourceEntries(r.Context(), owner, root, scope == "projects", q.Get("sizes") == "1")
		if err != nil {
			return err
		}
		writeJSON(w, 200, model.ResourceList{Entries: entries})
		return nil
	case mkdir:
		if name != "" {
			s.publishMu.Lock()
			err = root.MkdirAll(name, 0755)
			s.publishMu.Unlock()
		}
	case put:
		err = s.importResource(root, name, r.Body, archive)
	case del:
		if q.Get("token") != s.resourceToken(owner, filepath.Join(root.Name(), name), info) {
			return fmt.Errorf("%w: refresh before deleting a changed resource", model.ErrConflict)
		}
		err = root.RemoveAll(name)
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	return nil
}

func (s *Server) resourceEntries(ctx context.Context, owner string, root *os.Root, projects, sizes bool) ([]model.ResourceEntry, error) {
	items, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	entries := make([]model.ResourceEntry, 0, len(items))
	for _, item := range items {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !model.ValidResourcePath(item.Name()) || (projects && (!item.IsDir() || !model.ValidProjectName(item.Name()))) {
			continue
		}
		info, err := item.Info()
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			continue
		}
		entry := model.ResourceEntry{Path: filepath.Join(root.Name(), item.Name()), Name: item.Name(), IsDir: info.IsDir(), ModTime: info.ModTime().Unix()}
		if !info.IsDir() {
			entry.Size = info.Size()
		} else if sizes {
			entry.Size, err = purgefs.Size(ctx, root, item.Name())
			if err != nil {
				return nil, err
			}
		}
		if !projects {
			entry.Token = s.resourceToken(owner, entry.Path, info)
		}
		entries = append(entries, entry)
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].IsDir && !entries[j].IsDir })
	return entries, nil
}

// Bind a manual deletion to the worker, owner, configured root and listing
// metadata. A stale browser must not delete the same name on a new volume.
func (s *Server) resourceToken(owner, path string, info fs.FileInfo) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%d:%d:%d", s.storageID(owner), path, info.Mode(), info.Size(), info.ModTime().UnixNano()))))
}

func (s *Server) resourcesBusy(owner, project string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, ex := range s.execs {
		ex.mu.Lock()
		busy := !ex.done && ex.owner == owner && (project == "" || project == ex.req.Project)
		ex.mu.Unlock()
		if busy {
			return true
		}
	}
	return false
}
