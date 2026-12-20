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
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/purgefs"
)

func (s *Server) handlePurgeOutput(w http.ResponseWriter, r *http.Request) {
	var req model.WorkerPurgeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !model.ValidPathComponent(req.BatchID) || !model.ValidPathComponent(req.JobName) || len(req.ExecutionIDs) == 0 || slices.Contains(req.ExecutionIDs, "") {
		writeJSONError(w, http.StatusBadRequest, "invalid output identity")
		return
	}
	owner := callerOwner(r.Context())
	base, rel, err := s.outputLocation(owner, req.OutputDir, req.BatchID, req.JobName)
	if err != nil {
		writeJSONError(w, http.StatusForbidden, err.Error())
		return
	}
	dir := filepath.Join(base, rel)
	// An existing execution marker can establish the location during a read-only
	// inspection. Empty or absent paths require a previously recorded identity.
	expected := req.StorageID
	if req.DryRun && expected == "" {
		expected = s.storageID(owner)
	}
	if err := s.checkStorage(owner, expected); err != nil {
		writeJSONError(w, http.StatusConflict, err.Error())
		return
	}
	if !s.reserveSync(dir) {
		writeJSONError(w, http.StatusConflict, "output is in use")
		return
	}
	defer func() { s.mu.Lock(); delete(s.syncDirs, dir); s.mu.Unlock() }()
	root, err := os.OpenRoot(base)
	if err != nil {
		writeJSONError(w, http.StatusConflict, err.Error())
		return
	}
	defer root.Close()
	size, err := purgeOutput(r.Context(), root, rel, req)
	if err != nil {
		writeJSONError(w, http.StatusConflict, err.Error())
		return
	}
	if !req.DryRun {
		if err := purgefs.RemoveEmptyParent(root, rel); err != nil {
			writeJSONError(w, http.StatusConflict, err.Error())
			return
		}
		s.mu.Lock()
		for _, id := range req.ExecutionIDs {
			if rec, ok := s.ackedDirs[id]; ok && rec.owner == owner {
				delete(s.ackedDirs, id)
			}
			if ex, ok := s.execs[id]; ok && ex.owner == owner && ex.req.OutputDir == dir {
				ex.mu.Lock()
				if ex.done {
					delete(s.execs, id)
				}
				ex.mu.Unlock()
			}
		}
		s.mu.Unlock()
	}
	writeJSON(w, http.StatusOK, model.WorkerPurgeResponse{StorageID: expected, Bytes: size, Removed: !req.DryRun})
}

// Both storage reporting and cleanup must prove an output belongs to the
// requested job and worker. No path supplied by a job is used as a root.
func (s *Server) outputLocation(owner, raw, batch, name string) (string, string, error) {
	base := s.cfg.DataDir
	if owner != "" {
		base = filepath.Join(base, "owners", owner)
	}
	dir, err := s.resolveWorkerPath(owner, raw)
	if err != nil || dir == "" || !model.ValidPathComponent(batch) || !model.ValidPathComponent(name) {
		return "", "", errors.New("invalid output identity")
	}
	rel, err := filepath.Rel(base, dir)
	suffix := filepath.Join("jobs", batch, name)
	if err != nil || !filepath.IsLocal(rel) || (rel != suffix && !strings.HasSuffix(rel, string(filepath.Separator)+suffix)) ||
		(owner == "" && strings.HasPrefix(rel, "owners"+string(filepath.Separator))) {
		return "", "", errors.New("output is outside this worker's job storage")
	}
	return base, rel, nil
}

func purgeOutput(ctx context.Context, root *os.Root, rel string, req model.WorkerPurgeRequest) (int64, error) {
	info, err := purgefs.Inspect(root, rel)
	if err == nil && info == nil && req.StorageID == "" {
		return 0, errors.New("missing output without verified storage")
	}
	if err != nil || info == nil {
		return 0, err
	}
	if !info.IsDir() {
		return 0, errors.New("expected an output directory")
	}
	dir, err := root.OpenRoot(rel)
	if err != nil {
		return 0, err
	}
	defer dir.Close()
	// A second worker process may share the same storage. Use the same
	// nonblocking process lock as execution and recheck identity under lock.
	var lock *os.File
	if !req.DryRun {
		if _, err := purgefs.Inspect(dir, ".tarmac.lock"); err != nil {
			return 0, err
		}
		lock, err = acquireLockFile(filepath.Join(root.Name(), rel, ".tarmac.lock"))
		if err != nil {
			return 0, err
		}
		defer func() { releaseLockFile(lock) }()
	}
	size, entries, err := measureOutput(ctx, dir, req.ExecutionIDs, req.StorageID != "")
	if err != nil || req.DryRun {
		return size, err
	}
	for _, entry := range entries {
		if entry.Name() == ".tarmac.lock" || entry.Name() == "exit.json" || entry.Name() == executionMarker {
			continue
		}
		if err := ctx.Err(); err != nil {
			return size, err
		}
		if err := dir.RemoveAll(entry.Name()); err != nil {
			return size, err
		}
	}
	for _, name := range []string{"exit.json", executionMarker} {
		if err := dir.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			return size, err
		}
	}
	releaseLockFile(lock)
	lock = nil
	if err := dir.Remove(".tarmac.lock"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return size, err
	}
	dir.Close()
	if err := root.Remove(rel); err != nil {
		return size, err
	}
	return size, purgefs.ConfirmAbsent(root, rel)
}

const executionMarker = ".tarmac-execution"

func readOutputExecutionID(dir *os.Root) (string, error) {
	name := executionMarker
	info, err := dir.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		name = "exit.json"
		info, err = dir.Lstat(name)
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return "", errors.New("cannot verify execution identity")
	}
	data, err := dir.ReadFile(name)
	if err != nil {
		return "", err
	}
	if name == "exit.json" {
		var exit model.WorkerExitInfo
		if err := json.Unmarshal(data, &exit); err != nil {
			return "", err
		}
		return strings.TrimSpace(exit.ExecutionID), nil
	}
	return strings.TrimSpace(string(data)), nil
}

// A job may be interrupted before exit.json is written. An existing marker
// must always match, including after another controller reused the same name.
func verifyOutputOwner(dir *os.Root, ids []string) error {
	id, err := readOutputExecutionID(dir)
	if err != nil {
		return err
	}
	if id == "" || !slices.Contains(ids, id) {
		return errors.New("output belongs to a different execution")
	}
	return nil
}

// A job may be writing its output during a read-only scan. No process lock is
// acquired by this function. Only cleanup takes the lock before calling it.
func measureOutput(ctx context.Context, dir *os.Root, ids []string, verifiedStorage bool) (int64, []fs.DirEntry, error) {
	entries, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		return 0, nil, err
	}
	// Empty directories can remain after interrupted cleanup.
	if !verifiedStorage || (len(entries) > 0 && !(len(entries) == 1 && entries[0].Name() == ".tarmac.lock")) {
		if err := verifyOutputOwner(dir, ids); err != nil {
			return 0, nil, err
		}
	}
	size, err := purgefs.Size(ctx, dir, ".")
	return size, entries, err
}
