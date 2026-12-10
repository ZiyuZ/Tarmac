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

const syncDeleteManifestName = "__tarmac_delete__.json"

func (s *Server) handleSyncPlan(w http.ResponseWriter, r *http.Request) {
	var req model.SyncPlanRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid json: %v", err))
		return
	}
	destDir, err := s.resolveWorkerPath(callerOwner(r.Context()), req.DestDir)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid dest_dir: %v", err))
		return
	}
	if destDir == "" || !filepath.IsAbs(destDir) {
		writeJSONError(w, http.StatusBadRequest, "dest_dir must be an absolute path")
		return
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		writeJSONError(w, http.StatusInternalServerError, fmt.Sprintf("mkdir dest_dir: %v", err))
		return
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
		for rel := range existing {
			if !wanted[rel] {
				toDelete = append(toDelete, rel)
			}
		}
		sort.Strings(toDelete)
	}

	writeJSON(w, http.StatusOK, model.SyncPlanResponse{
		NeedUpload: needUpload,
		ToDelete:   toDelete,
	})
}

func (s *Server) handleSyncApply(w http.ResponseWriter, r *http.Request) {
	destDir, err := s.resolveWorkerPath(callerOwner(r.Context()), r.URL.Query().Get("dest_dir"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid dest_dir: %v", err))
		return
	}
	if destDir == "" || !filepath.IsAbs(destDir) {
		writeJSONError(w, http.StatusBadRequest, "dest_dir must be an absolute path")
		return
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		writeJSONError(w, http.StatusInternalServerError, fmt.Sprintf("mkdir dest_dir: %v", err))
		return
	}

	gz, err := gzip.NewReader(r.Body)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid gzip stream: %v", err))
		return
	}
	defer gz.Close()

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
		}
	}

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
