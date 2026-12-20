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

type resourceOp int

const (
	resOpList resourceOp = iota
	resOpDownload
	resOpMkdir
	resOpPut
	resOpDelete
)

type resourceReq struct {
	op      resourceOp
	scope   string
	rel     string
	name    string
	root    string
	token   string
	sizes   bool
	archive bool
}

func (req resourceReq) isWrite() bool {
	return req.op == resOpPut || req.op == resOpMkdir
}

func parseResourceRequest(r *http.Request) (resourceReq, error) {
	q := r.URL.Query()
	scope, project, rawName := q.Get("scope"), q.Get("project"), q.Get("path")
	download, mkdir, archive := q.Get("download") == "1", q.Get("mkdir") == "1", q.Get("tar") == "1"

	var op resourceOp
	switch r.Method {
	case http.MethodGet:
		if mkdir || archive {
			return resourceReq{}, model.ErrInvalidInput
		}
		if download {
			if rawName == "" {
				return resourceReq{}, model.ErrInvalidInput
			}
			op = resOpDownload
		} else {
			op = resOpList
		}
	case http.MethodPut:
		if download || (mkdir && archive) {
			return resourceReq{}, model.ErrInvalidInput
		}
		if mkdir {
			op = resOpMkdir
		} else {
			op = resOpPut
		}
	case http.MethodDelete:
		if download || mkdir || archive {
			return resourceReq{}, model.ErrInvalidInput
		}
		op = resOpDelete
	default:
		return resourceReq{}, model.ErrInvalidInput
	}

	if (rawName != "" && !model.ValidResourcePath(rawName)) ||
		(rawName == "" && op != resOpList && !(op == resOpMkdir && scope == "project")) ||
		(scope != "project" && project != "") {
		return resourceReq{}, model.ErrInvalidInput
	}

	var rel string
	switch scope {
	case "projects":
		if op != resOpList || rawName != "" {
			return resourceReq{}, model.ErrInvalidInput
		}
		rel = "projects"
	case "shared":
		rel = "shared"
	case "project":
		if !model.ValidProjectName(project) {
			return resourceReq{}, fmt.Errorf("%w: invalid project name", model.ErrInvalidInput)
		}
		rel = filepath.Join("projects", project)
	default:
		return resourceReq{}, fmt.Errorf("%w: invalid resource scope", model.ErrInvalidInput)
	}

	return resourceReq{
		op:      op,
		scope:   scope,
		rel:     rel,
		name:    filepath.FromSlash(rawName),
		root:    q.Get("root"),
		token:   q.Get("token"),
		sizes:   q.Get("sizes") == "1",
		archive: archive,
	}, nil
}

func downloadResource(w http.ResponseWriter, root *os.Root, name string, info fs.FileInfo) error {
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
}

func (s *Server) serveResources(w http.ResponseWriter, r *http.Request) error {
	owner := callerOwner(r.Context())
	if err := s.checkStorage(owner, r.URL.Query().Get("storage_id")); err != nil {
		return fmt.Errorf("%w: %v", model.ErrConflict, err)
	}
	req, err := parseResourceRequest(r)
	if err != nil {
		return err
	}
	if req.op == resOpDelete {
		if !s.resourceMu.TryLock() {
			return fmt.Errorf("%w: resource transfer in progress", model.ErrConflict)
		}
		defer s.resourceMu.Unlock()
	} else if req.isWrite() || req.op == resOpDownload {
		s.resourceMu.RLock()
		defer s.resourceMu.RUnlock()
	}

	create := req.isWrite()
	base, err := s.openResources(owner, req.root, create)
	if err == nil {
		defer base.Close()
	}
	var root *os.Root
	if err == nil {
		root, err = resourceSubdir(base, req.rel, create)
	}
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) && req.op == resOpList && req.name == "" {
			writeJSON(w, http.StatusOK, model.ResourceList{Entries: []model.ResourceEntry{}})
			return nil
		}
		return err
	}
	defer root.Close()

	var info fs.FileInfo
	if req.name != "" {
		info, err = purgefs.Inspect(root, req.name)
		if err != nil {
			return fmt.Errorf("%w: %v", model.ErrInvalidInput, err)
		}
		if !create && info == nil {
			return fs.ErrNotExist
		}
		if create && info != nil {
			return fmt.Errorf("%w: resource already exists", model.ErrConflict)
		}
	}

	switch req.op {
	case resOpDownload:
		return downloadResource(w, root, req.name, info)
	case resOpList:
		if req.name != "" {
			if !info.IsDir() {
				return fmt.Errorf("%w: expected a directory", model.ErrInvalidInput)
			}
			root, err = root.OpenRoot(req.name)
			if err != nil {
				return err
			}
			defer root.Close()
		}
		entries, err := s.resourceEntries(r.Context(), owner, root, req.scope == "projects", req.sizes)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, model.ResourceList{Entries: entries})
		return nil
	case resOpMkdir:
		if req.name != "" {
			s.publishMu.Lock()
			err = root.MkdirAll(req.name, 0755)
			s.publishMu.Unlock()
		}
	case resOpPut:
		err = s.importResource(root, req.name, r.Body, req.archive)
	case resOpDelete:
		targetPath := filepath.Join(root.Name(), req.name)
		if req.token != s.resourceToken(owner, targetPath, info) {
			return fmt.Errorf("%w: refresh before deleting a changed resource", model.ErrConflict)
		}
		if holder, busy := s.resourceBusy(owner, targetPath, root.Name()); busy {
			return resourceBusyError(holder)
		}
		err = root.RemoveAll(req.name)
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
