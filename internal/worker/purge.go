package worker

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/safefs"
)

func (s *Server) handlePurgeOutput(w http.ResponseWriter, r *http.Request) {
	var req model.WorkerPurgeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !model.ValidPathComponent(req.BatchID) || !model.ValidPathComponent(req.JobName) {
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

	if !req.DryRun {
		lockPath := filepath.Join(dir, ".tarmac.lock")
		if _, err := os.Stat(lockPath); err == nil {
			lock, err := acquireLockFile(lockPath)
			if err != nil {
				writeJSONError(w, http.StatusConflict, "output is locked")
				return
			}
			releaseLockFile(lock)
		}
	}

	size, err := safefs.Process(r.Context(), root, rel, req.DryRun)
	if err != nil {
		writeJSONError(w, http.StatusConflict, err.Error())
		return
	}
	if !req.DryRun {
		if err := safefs.RemoveEmptyParent(root, rel); err != nil {
			writeJSONError(w, http.StatusConflict, err.Error())
			return
		}
		s.mu.Lock()
		for id, rec := range s.ackedDirs {
			if rec.owner == owner && rec.dir == dir {
				delete(s.ackedDirs, id)
			}
		}
		for id, ex := range s.execs {
			if ex.owner == owner && ex.req.OutputDir == dir {
				ex.mu.Lock()
				if ex.done {
					delete(s.execs, id)
				}
				ex.mu.Unlock()
			}
		}
		s.mu.Unlock()
	}
	writeJSON(w, http.StatusOK, model.WorkerPurgeResponse{Bytes: size, Removed: !req.DryRun})
}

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
