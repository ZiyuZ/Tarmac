package worker

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

const syncedFilesManifest = ".tarmac/synced-files.json"

// Resolve symlinks before reserving a workspace. A first sync may need
// to create the destination beneath an existing symlinked work root.
func (s *Server) workspacePath(owner, raw string) (string, error) {
	dir, err := s.resolveWorkerPath(owner, raw)
	if err != nil {
		return "", err
	}
	if dir == "" {
		return "", errors.New("workspace directory is required")
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	var suffix string
	for {
		resolved, err := filepath.EvalSymlinks(dir)
		if err == nil {
			return filepath.Join(resolved, suffix), nil
		}
		if !errors.Is(err, os.ErrNotExist) || filepath.Dir(dir) == dir {
			return "", err
		}
		suffix = filepath.Join(filepath.Base(dir), suffix)
		dir = filepath.Dir(dir)
	}
}

// A parent reset also affects its children. Use path components so that
// "train" and "train-2" remain independent.
func workspacesOverlap(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	ab, err := filepath.Rel(a, b)
	if err == nil && filepath.IsLocal(ab) {
		return true
	}
	ba, err := filepath.Rel(b, a)
	return err == nil && filepath.IsLocal(ba)
}

// Caller holds s.mu.
func (s *Server) syncingLocked(dir string) bool {
	for dest := range s.syncDirs {
		if workspacesOverlap(dir, dest) {
			return true
		}
	}
	return false
}

// Serialize workspace admission with /exec but never hold the server lock
// while scanning the filesystem or receiving an upload.
func (s *Server) reserveSync(dir string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.syncingLocked(dir) {
		return false
	}
	for _, ex := range s.execs {
		ex.mu.Lock()
		busy := !ex.done && (workspacesOverlap(dir, ex.req.WorkDir) || workspacesOverlap(dir, ex.req.OutputDir))
		ex.mu.Unlock()
		if busy {
			return false
		}
	}
	s.syncDirs[dir] = true
	return true
}

func (s *Server) beginSync(w http.ResponseWriter, r *http.Request, raw, resourceRoot string) (string, func()) {
	dir, err := s.workspacePath(callerOwner(r.Context()), raw)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid dest_dir: %v", err))
		return "", nil
	}
	owner := callerOwner(r.Context())
	resourceDir, err := s.resourcePath(owner, resourceRoot)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return "", nil
	}
	resourceDir, err = s.workspacePath("", resourceDir)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return "", nil
	}
	if workspacesOverlap(dir, resourceDir) {
		writeJSONError(w, http.StatusConflict, "workspace overlaps resource storage")
		return "", nil
	}
	if !s.reserveSync(dir) {
		writeJSONError(w, http.StatusConflict, "workspace is in use")
		return "", nil
	}
	release := func() {
		s.mu.Lock()
		delete(s.syncDirs, dir)
		s.mu.Unlock()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		release()
		writeJSONError(w, http.StatusInternalServerError, fmt.Sprintf("mkdir dest_dir: %v", err))
		return "", nil
	}
	return dir, release
}

func loadSyncedFilesManifest(destDir string) (map[string]bool, bool) {
	p := filepath.Join(destDir, filepath.FromSlash(syncedFilesManifest))
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, false
	}
	var list []string
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, false
	}
	set := make(map[string]bool, len(list))
	for _, rel := range list {
		rel = filepath.ToSlash(filepath.Clean(rel))
		if rel != "" && rel != "." {
			set[rel] = true
		}
	}
	return set, true
}

func saveSyncedFilesManifest(destDir string, tracked map[string]bool) error {
	list := make([]string, 0, len(tracked))
	for rel := range tracked {
		list = append(list, rel)
	}
	sort.Strings(list)
	data, err := json.Marshal(list)
	if err != nil {
		return err
	}
	p := filepath.Join(destDir, filepath.FromSlash(syncedFilesManifest))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o644)
}

const syncDeleteManifestName = "__tarmac_delete__.json"

func (s *Server) handleSyncPlan(w http.ResponseWriter, r *http.Request) {
	var req model.SyncPlanRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid json: %v", err))
		return
	}
	destDir, release := s.beginSync(w, r, req.DestDir, req.ResourceRoot)
	if release == nil {
		return
	}
	defer release()

	if req.Reset {
		entries, readErr := os.ReadDir(destDir)
		if readErr == nil {
			for _, ent := range entries {
				if ent.Name() == ".tarmac.lock" {
					continue
				}
				_ = os.RemoveAll(filepath.Join(destDir, ent.Name()))
			}
		}
	}

	existing := make(map[string]fs.FileInfo)
	if err := filepath.WalkDir(destDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == destDir {
			return nil
		}
		name := d.Name()
		if d.IsDir() && (name == ".git" || name == ".tarmac") {
			return filepath.SkipDir
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(destDir, p)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		existing[filepath.ToSlash(rel)] = info
		return nil
	}); err != nil {
		writeJSONError(w, http.StatusInternalServerError, fmt.Sprintf("scan dest_dir: %v", err))
		return
	}

	needUpload := make([]string, 0)
	wanted := make(map[string]bool, len(req.Files))
	for _, f := range req.Files {
		rel := filepath.ToSlash(filepath.Clean(f.Path))
		if rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || filepath.IsAbs(f.Path) {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid file path %q", f.Path))
			return
		}
		wanted[rel] = true

		info, ok := existing[rel]
		if !ok || info.Size() != f.Size {
			needUpload = append(needUpload, rel)
			continue
		}
		if f.Mode != 0 && uint32(info.Mode().Perm()) != (f.Mode&0o777) {
			needUpload = append(needUpload, rel)
			continue
		}
		sum, err := fileSHA256Hex(filepath.Join(destDir, filepath.FromSlash(rel)))
		if err != nil || sum != f.SHA256 {
			needUpload = append(needUpload, rel)
		}
	}

	toDelete := make([]string, 0)
	if req.DeleteExtra {
		tracked, ok := loadSyncedFilesManifest(destDir)
		if ok {
			for rel := range tracked {
				if !wanted[rel] {
					if _, exists := existing[rel]; exists {
						toDelete = append(toDelete, rel)
					}
				}
			}
			sort.Strings(toDelete)
		} else if len(needUpload) == 0 && len(wanted) > 0 {
			_ = saveSyncedFilesManifest(destDir, wanted)
		}
	}

	writeJSON(w, http.StatusOK, model.SyncPlanResponse{
		NeedUpload: needUpload,
		ToDelete:   toDelete,
	})
}

func (s *Server) handleSyncApply(w http.ResponseWriter, r *http.Request) {
	destDir, release := s.beginSync(w, r, r.URL.Query().Get("dest_dir"), r.URL.Query().Get("resource_root"))
	if release == nil {
		return
	}
	defer release()

	gz, err := gzip.NewReader(r.Body)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid gzip stream: %v", err))
		return
	}
	defer gz.Close()

	tracked, ok := loadSyncedFilesManifest(destDir)
	if !ok {
		tracked = make(map[string]bool)
	}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid tar stream: %v", err))
			return
		}

		if hdr.Name == syncDeleteManifestName {
			var toDelete []string
			if err := json.NewDecoder(tr).Decode(&toDelete); err != nil {
				writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid delete manifest: %v", err))
				return
			}
			for _, rel := range toDelete {
				target, _, err := safeResolvePath(destDir, filepath.FromSlash(rel))
				if err != nil {
					writeJSONError(w, http.StatusBadRequest, err.Error())
					return
				}
				_ = os.Remove(target)
				pruneEmptyParents(filepath.Dir(target), destDir)
				delete(tracked, filepath.ToSlash(filepath.Clean(rel)))
			}
			continue
		}

		targetPath, _, err := safeResolvePath(destDir, filepath.FromSlash(hdr.Name))
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			mode := os.FileMode(hdr.Mode).Perm()
			if mode == 0 {
				mode = 0o755
			}
			if err := os.MkdirAll(targetPath, mode); err != nil {
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
		case tar.TypeReg, tar.TypeRegA:
			parent := filepath.Dir(targetPath)
			if err := os.MkdirAll(parent, 0o755); err != nil {
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			mode := os.FileMode(hdr.Mode).Perm()
			if mode == 0 {
				mode = 0o644
			}
			if err := writeTarFileAtomic(targetPath, tr, mode); err != nil {
				writeJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			tracked[filepath.ToSlash(filepath.Clean(hdr.Name))] = true
		}
	}

	_ = saveSyncedFilesManifest(destDir, tracked)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func writeTarFileAtomic(targetPath string, r io.Reader, mode os.FileMode) error {
	parent := filepath.Dir(targetPath)
	tmp, err := os.CreateTemp(parent, ".tarmac-sync-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := io.Copy(tmp, r); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, targetPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func pruneEmptyParents(dir, stopAt string) {
	stopClean := filepath.Clean(stopAt)
	for {
		cur := filepath.Clean(dir)
		if cur == stopClean || cur == "." || cur == string(filepath.Separator) {
			return
		}
		if err := os.Remove(cur); err != nil {
			return
		}
		dir = filepath.Dir(cur)
	}
}

func fileSHA256Hex(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
