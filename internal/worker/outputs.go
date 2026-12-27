package worker

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/logpage"
	"github.com/ZiyuZ/Tarmac/internal/model"
)

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	execID := r.PathValue("exec_id")
	logPath, done, ok, forbidden := s.resolveLogPath(callerOwner(r.Context()), execID)
	if forbidden {
		writeJSONError(w, http.StatusForbidden, "forbidden")
		return
	}
	if !ok {
		writeJSONError(w, http.StatusNotFound, "execution not found")
		return
	}
	query, err := logpage.ParseQuery(r.URL.Query())
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	limit := int64(defaultLogLimit)
	if raw := r.URL.Query().Get("limit"); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v <= 0 {
			writeJSONError(w, http.StatusBadRequest, "invalid limit")
			return
		}
		if v > maxLogLimit {
			v = maxLogLimit
		}
		limit = v
	}

	if logPath == "" {
		writeJSON(w, http.StatusOK, model.WorkerLogsResponse{NextOffset: query.Offset, EOF: done})
		return
	}
	f, err := os.Open(logPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSON(w, http.StatusOK, model.WorkerLogsResponse{Data: "", NextOffset: query.Offset, EOF: done})
			return
		}
		writeJSONError(w, http.StatusInternalServerError, fmt.Sprintf("open log: %v", err))
		return
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, fmt.Sprintf("stat log: %v", err))
		return
	}
	page, err := query.Read(r.Context(), f, limit, st.Size(), done)
	if errors.Is(err, logpage.ErrRecordTooLarge) {
		writeJSONError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) handleFiles(w http.ResponseWriter, r *http.Request) {
	execID := r.PathValue("exec_id")
	baseDir, ok, forbidden := s.resolveOutputDir(callerOwner(r.Context()), execID)
	if forbidden {
		writeJSONError(w, http.StatusForbidden, "forbidden")
		return
	}
	if !ok {
		writeJSONError(w, http.StatusNotFound, "execution not found")
		return
	}
	relPath := r.URL.Query().Get("path")
	targetPath, cleanRel, err := safeResolvePath(baseDir, relPath)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	info, err := os.Stat(targetPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSONError(w, http.StatusNotFound, "path not found")
			return
		}
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	listMode := r.URL.Query().Get("list") == "1"
	downloadMode := r.URL.Query().Get("download") == "1"

	if downloadMode && info.IsDir() {
		writeJSONError(w, http.StatusBadRequest, "cannot download a directory as a file")
		return
	}
	if info.IsDir() || listMode {
		if !info.IsDir() {
			writeJSONError(w, http.StatusBadRequest, "path is not a directory")
			return
		}
		entries, err := os.ReadDir(targetPath)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		out := make([]model.WorkerFileEntry, 0, len(entries))
		for _, entry := range entries {
			if (cleanRel == "" || cleanRel == ".") && entry.Name() == ".tarmac.lock" {
				continue
			}
			fi, err := entry.Info()
			if err != nil {
				continue
			}
			entryRel := entry.Name()
			if cleanRel != "" && cleanRel != "." {
				entryRel = filepath.ToSlash(filepath.Join(cleanRel, entry.Name()))
			}
			out = append(out, model.WorkerFileEntry{
				Name:      entry.Name(),
				Path:      entryRel,
				IsDir:     entry.IsDir(),
				SizeBytes: fi.Size(),
				ModTime:   fi.ModTime().UTC().Unix(),
			})
		}
		writeJSON(w, http.StatusOK, model.WorkerFilesListResponse{
			Path:    filepath.ToSlash(cleanRel),
			Entries: out,
		})
		return
	}

	if downloadMode {
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filepath.Base(targetPath)}))
	}
	http.ServeFile(w, r, targetPath)
}

func safeResolvePath(baseDir, relPath string) (string, string, error) {
	baseAbs, err := filepath.Abs(baseDir)
	if err != nil {
		return "", "", fmt.Errorf("invalid base dir: %w", err)
	}
	if baseReal, err := filepath.EvalSymlinks(baseAbs); err == nil {
		baseAbs = baseReal
	}

	if relPath == "" {
		return baseAbs, ".", nil
	}
	if filepath.IsAbs(relPath) {
		return "", "", errors.New("path must be relative")
	}

	cleanRel := filepath.Clean(relPath)
	if cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(filepath.Separator)) {
		return "", "", errors.New("path traversal denied")
	}

	joined := filepath.Join(baseAbs, cleanRel)
	targetAbs, err := filepath.Abs(joined)
	if err != nil {
		return "", "", fmt.Errorf("invalid target path: %w", err)
	}
	if targetReal, err := filepath.EvalSymlinks(targetAbs); err == nil {
		targetAbs = targetReal
	}

	relCheck, err := filepath.Rel(baseAbs, targetAbs)
	if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", "", errors.New("path escapes output_dir")
	}
	return targetAbs, cleanRel, nil
}

func (s *Server) handleAck(w http.ResponseWriter, r *http.Request) {
	execID := r.PathValue("exec_id")
	caller := callerOwner(r.Context())

	s.mu.Lock()
	defer s.mu.Unlock()
	ex, ok := s.execs[execID]
	if !ok {
		writeJSONError(w, http.StatusNotFound, "execution not found")
		return
	}
	if !canAccess(caller, ex.owner) {
		writeJSONError(w, http.StatusForbidden, "forbidden")
		return
	}
	ex.mu.Lock()
	done := ex.done
	ex.mu.Unlock()
	if !done {
		writeJSONError(w, http.StatusConflict, "execution is still running")
		return
	}
	record := ackedRecord{dir: ex.req.OutputDir, owner: ex.owner}
	if ex.startedAt != 0 {
		record.logPath = ex.logPath
	}
	s.ackedDirs[execID] = record
	delete(s.execs, execID)
	writeJSON(w, http.StatusOK, map[string]any{"acked": execID})
}

func (s *Server) resolveOutputDir(caller, execID string) (string, bool, bool) {
	s.mu.RLock()
	ex, ok := s.execs[execID]
	acked, ackedOK := s.ackedDirs[execID]
	s.mu.RUnlock()
	if ok {
		if !canAccess(caller, ex.owner) {
			return "", false, true
		}
		ex.mu.Lock()
		dir := ex.req.OutputDir
		ex.mu.Unlock()
		return dir, true, false
	}
	if ackedOK {
		if !canAccess(caller, acked.owner) {
			return "", false, true
		}
		return acked.dir, true, false
	}
	return "", false, false
}

func (s *Server) resolveLogPath(caller, execID string) (string, bool, bool, bool) {
	s.mu.RLock()
	ex, ok := s.execs[execID]
	acked, ackedOK := s.ackedDirs[execID]
	s.mu.RUnlock()
	if ok {
		if !canAccess(caller, ex.owner) {
			return "", false, false, true
		}
		ex.mu.Lock()
		// A queued or pre-launch cancelled attempt has not truncated output.log.
		p := ""
		if ex.startedAt != 0 {
			p = ex.logPath
		}
		done := ex.done
		ex.mu.Unlock()
		return p, done, true, false
	}
	if ackedOK {
		if !canAccess(caller, acked.owner) {
			return "", false, false, true
		}
		return acked.logPath, true, true, false
	}
	return "", false, false, false
}

// loadAckedOutputs rebuilds the execution-ID -> output-dir index from persisted
// job directories so files and logs remain browsable after a worker restart.
func (s *Server) loadAckedOutputs() {
	s.scanOwnerOutputs("", s.cfg.DataDir)
	ownersDir := filepath.Join(s.cfg.DataDir, "owners")
	owners, err := os.ReadDir(ownersDir)
	if err != nil {
		return
	}
	for _, entry := range owners {
		if !entry.Type().IsDir() || !model.ValidPathComponent(entry.Name()) {
			continue
		}
		s.scanOwnerOutputs(entry.Name(), filepath.Join(ownersDir, entry.Name()))
	}
}

func (s *Server) scanOwnerOutputs(owner, base string) {
	jobsRoot, err := os.OpenRoot(filepath.Join(base, "jobs"))
	if err != nil {
		return
	}
	defer jobsRoot.Close()
	batches, err := fs.ReadDir(jobsRoot.FS(), ".")
	if err != nil {
		return
	}
	for _, batch := range batches {
		if !batch.Type().IsDir() {
			continue
		}
		batchRoot, err := jobsRoot.OpenRoot(batch.Name())
		if err != nil {
			continue
		}
		jobs, err := fs.ReadDir(batchRoot.FS(), ".")
		if err == nil {
			for _, job := range jobs {
				if !job.Type().IsDir() {
					continue
				}
				jobRoot, err := batchRoot.OpenRoot(job.Name())
				if err != nil {
					continue
				}
				if data, err := jobRoot.ReadFile("exit.json"); err == nil {
					var exit model.WorkerExitInfo
					if json.Unmarshal(data, &exit) == nil && exit.ExecutionID != "" {
						logPath := ""
						if info, statErr := jobRoot.Lstat("output.log"); statErr == nil && info.Mode().IsRegular() {
							logPath = filepath.Join(jobRoot.Name(), "output.log")
						}
						s.ackedDirs[exit.ExecutionID] = ackedRecord{
							dir:     jobRoot.Name(),
							owner:   owner,
							logPath: logPath,
						}
					}
				}
				jobRoot.Close()
			}
		}
		batchRoot.Close()
	}
}
