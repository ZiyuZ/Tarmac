package worker

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/purgefs"
)

func (s *Server) handleDeleteSource(w http.ResponseWriter, r *http.Request) {
	if callerOwner(r.Context()) != "" {
		writeJSONError(w, 403, "source deletion requires a managed worker")
		return
	}
	var req model.DeleteSourceRequest
	if json.NewDecoder(r.Body).Decode(&req) != nil || req.Reference.Token == "" ||
		!model.ValidExternalPath(req.Reference.Path) || !filepath.IsAbs(req.Reference.Path) ||
		!model.ValidExternalName(req.Reference.Name) || req.Reference.Project != "" && !model.ValidProjectName(req.Reference.Project) {
		writeJSONError(w, 400, "invalid resource registration")
		return
	}
	if err := s.checkStorage("", req.StorageID); err != nil {
		writeJSONError(w, 409, err.Error())
		return
	}
	if !s.resourceMu.TryLock() {
		writeJSONError(w, 409, "resource transfer in progress")
		return
	}
	defer s.resourceMu.Unlock()
	if holder, busy := s.resourceBusy("", req.Reference.Path, ""); busy {
		writeResourceError(w, resourceBusyError(holder))
		return
	}
	result, err := s.deleteSource(r, req)
	if err != nil {
		writeResourceError(w, err)
		return
	}
	writeJSON(w, 200, result)
}

func (s *Server) deleteSource(r *http.Request, req model.DeleteSourceRequest) (model.DeleteSourceResponse, error) {
	var result model.DeleteSourceResponse
	ref := req.Reference
	target := filepath.Clean(ref.Path)
	if filepath.Dir(target) == "/" {
		return result, fmt.Errorf("%w: cannot delete a top-level path", model.ErrInvalidInput)
	}
	// Walk from the filesystem root, rejecting links in every component.
	// RemoveAll below is confined to the already opened parent directory.
	root, err := os.OpenRoot("/")
	if err != nil {
		return result, err
	}
	defer root.Close()
	rel := strings.TrimPrefix(target, "/")
	info, err := purgefs.Inspect(root, rel)
	if err != nil {
		return result, fmt.Errorf("%w: %v", model.ErrInvalidInput, err)
	}
	if info == nil {
		return result, fs.ErrNotExist
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		return result, fmt.Errorf("%w: expected file or directory", model.ErrInvalidInput)
	}
	volume, err := s.resourcePath("", req.ResourceRoot)
	if err != nil {
		return result, err
	}
	protected := append(req.Protected, s.cfg.DataDir, volume)
	for _, path := range protected {
		resolved, err := s.workspacePath("", path)
		if err != nil {
			return result, fmt.Errorf("%w: cannot verify protected path: %v", model.ErrConflict, err)
		}
		if workspacesOverlap(target, resolved) || workspacesOverlap(target, path) {
			return result, fmt.Errorf("%w: source overlaps managed storage or another registration", model.ErrConflict)
		}
	}
	for _, prefix := range []string{"/etc", "/boot", "/usr", "/bin", "/sbin", "/lib", "/lib64", "/dev", "/proc", "/sys", "/run"} {
		if workspacesOverlap(target, prefix) {
			return result, fmt.Errorf("%w: protected system path", model.ErrInvalidInput)
		}
	}
	home, _ := os.UserHomeDir()
	cwd, _ := os.Getwd()
	for _, dir := range []string{home, cwd} {
		if child, err := filepath.Rel(target, dir); err == nil && filepath.IsLocal(child) {
			return result, fmt.Errorf("%w: protected home or working directory", model.ErrInvalidInput)
		}
	}
	identity, err := sourceIdentity(target, info)
	if err != nil {
		return result, err
	}
	result.IsDir = info.IsDir()
	token := fmt.Sprintf("%x", sha256.Sum256([]byte(s.resourceToken("", target, info)+"\x00"+ref.Token+"\x00"+identity)))
	if req.SourceToken == "" {
		result.SourceToken = token
		return result, nil
	}
	if req.SourceToken != token {
		return result, fmt.Errorf("%w: source changed, review it again", model.ErrConflict)
	}
	parent, err := root.OpenRoot(filepath.Dir(rel))
	if err != nil {
		return result, err
	}
	defer parent.Close()
	name := filepath.Base(rel)
	current, err := parent.Lstat(name)
	if err != nil || !os.SameFile(current, info) {
		return result, fmt.Errorf("%w: source changed before deletion", model.ErrConflict)
	}
	if err := r.Context().Err(); err != nil {
		return result, err
	}
	if err := parent.RemoveAll(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return result, err
	}
	if err := purgefs.ConfirmAbsent(parent, name); err != nil {
		return result, err
	}
	result.Removed = true
	return result, nil
}
