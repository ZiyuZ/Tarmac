package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/logpage"
	"github.com/ZiyuZ/Tarmac/internal/model"
)

func (c *Controller) handleJobLogs(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	job, err := c.store.GetJob(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	query, err := logpage.ParseQuery(r.URL.Query())
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	var archive *os.File
	if values := r.URL.Query(); values.Has("attempt") {
		n, err := strconv.Atoi(values.Get("attempt"))
		if err != nil || n < 1 || len(values["attempt"]) != 1 || values.Get("follow") == "1" {
			writeJSONError(w, http.StatusBadRequest, "attempt must be a positive integer and cannot be followed")
			return
		}
		if n != job.Attempt || job.ExecutionID == "" {
			archive, err = c.openAttemptLog(r, n)
			if err != nil {
				writeErr(w, err)
				return
			}
			defer archive.Close()
		}
	}
	client, online := c.transport.Client(job.AssignedNode)
	remote := online && job.ExecutionID != ""
	readPage := func() (*model.WorkerLogsResponse, error) {
		if archive != nil {
			stat, err := archive.Stat()
			if err != nil {
				return nil, err
			}
			return query.Read(r.Context(), archive, 65536, stat.Size(), true)
		}
		if remote {
			logs, err := client.Logs(r.Context(), job.ExecutionID, query, 65536)
			if err == nil || errors.Is(err, logpage.ErrRecordTooLarge) {
				return logs, err
			}
			remote = false
		}
		return c.readLocalJobLogs(r.Context(), job, query, 65536)
	}

	logs, err := readPage()
	if err != nil {
		code := http.StatusInternalServerError
		if errors.Is(err, logpage.ErrRecordTooLarge) {
			code = http.StatusUnprocessableEntity
		}
		writeJSONError(w, code, err.Error())
		return
	}
	if r.URL.Query().Get("follow") != "1" {
		writeJSON(w, http.StatusOK, logs)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSONError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Connection", "keep-alive")
	flusher.Flush()

	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		if logs.Data != "" {
			b, _ := json.Marshal(logs)
			if _, err := fmt.Fprintf(w, "event: log\ndata: %s\n\n", b); err != nil {
				return
			}
			flusher.Flush()
		}
		advanced := logs.NextOffset > query.Offset
		query.Offset, query.Tail = logs.NextOffset, nil
		if logs.EOF || (!remote && !advanced) {
			_, _ = fmt.Fprintf(w, "event: eof\ndata: {}\n\n")
			flusher.Flush()
			return
		}
		if !advanced {
			select {
			case <-r.Context().Done():
				return
			case <-ticker.C:
			}
		}
		logs, err = readPage()
		if err != nil {
			b, _ := json.Marshal(err.Error())
			_, _ = fmt.Fprintf(w, "event: error\ndata: %s\n\n", b)
			flusher.Flush()
			return
		}
	}
}

func (c *Controller) readLocalJobLogs(ctx context.Context, job *model.Job, query logpage.Query, limit int64) (*model.WorkerLogsResponse, error) {
	if job.ExecutionID == "" || job.Status == model.JobStatusQueued || job.Status == model.JobStatusSyncing {
		return &model.WorkerLogsResponse{NextOffset: query.Offset, EOF: job.Status.IsTerminal()}, nil
	}
	candidates := []string{c.logPath(job.ID)}
	// OutputDir is reused across retries. A pre-launch failure has no log.
	if job.OutputDir != "" && (job.Status == model.JobStatusRunning || job.ExitCode != nil) {
		candidates = append(candidates, filepath.Join(job.OutputDir, "output.log"))
	}
	for _, p := range candidates {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		st, err := f.Stat()
		if err != nil {
			_ = f.Close()
			continue
		}
		page, err := query.Read(ctx, f, limit, st.Size(), job.Status.IsTerminal())
		_ = f.Close()
		return page, err
	}
	return &model.WorkerLogsResponse{NextOffset: query.Offset, EOF: job.Status.IsTerminal()}, nil
}

func (c *Controller) handleJobMetrics(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if q := r.URL.Query(); q.Get("count") == "1" {
		if len(q) != 1 {
			writeJSONError(w, http.StatusBadRequest, "count requires an unfiltered current execution")
			return
		}
		n, err := c.store.CountCurrentJobMetrics(r.Context(), id)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]int{"count": n})
		return
	}
	afterID, _ := strconv.ParseInt(r.URL.Query().Get("after_id"), 10, 64)
	includeMessages := r.URL.Query().Get("include_messages") == "1"
	var (
		metrics []*model.JobMetric
		err     error
	)
	switch attemptParam := r.URL.Query().Get("attempt"); attemptParam {
	case "", "current":
		metrics, err = c.store.ListCurrentJobReports(r.Context(), id, afterID, includeMessages)
	case "all":
		metrics, err = c.store.ListJobReports(r.Context(), id, afterID, includeMessages)
	default:
		n, parseErr := strconv.Atoi(attemptParam)
		if parseErr != nil || n < 1 {
			writeJSONError(w, http.StatusBadRequest, "attempt must be current, all, or a positive integer")
			return
		}
		job, getErr := c.store.GetJob(r.Context(), id)
		if getErr != nil {
			writeErr(w, getErr)
			return
		}
		execID := ""
		if job.Attempt == n && job.ExecutionID != "" {
			execID = job.ExecutionID
		} else {
			attempts, listErr := c.store.ListJobAttempts(r.Context(), id)
			if listErr != nil {
				writeErr(w, listErr)
				return
			}
			for _, a := range attempts {
				if a.Attempt == n {
					execID = a.ExecutionID
					break
				}
			}
		}
		metrics, err = c.store.ListExecutionJobReports(r.Context(), id, execID, afterID, includeMessages)
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	if metrics == nil {
		metrics = []*model.JobMetric{}
	}
	writeJSON(w, http.StatusOK, metrics)
}

type lazyDownloadWriter struct {
	w           http.ResponseWriter
	disposition string
	wrote       bool
}

func (l *lazyDownloadWriter) Write(p []byte) (int, error) {
	if !l.wrote {
		l.wrote = true
		if l.disposition != "" {
			l.w.Header().Set("Content-Disposition", l.disposition)
		}
	}
	return l.w.Write(p)
}

func (c *Controller) handleJobFiles(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	job, err := c.store.GetJob(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	relPath := r.URL.Query().Get("path")
	download := r.URL.Query().Get("download") == "1"

	if client, ok := c.transport.Client(job.AssignedNode); ok && job.ExecutionID != "" {
		if download {
			disp := mime.FormatMediaType("attachment", map[string]string{"filename": filepath.Base(strings.TrimSpace(relPath))})
			dw := &lazyDownloadWriter{w: w, disposition: disp}
			if _, err := client.DownloadFile(r.Context(), job.ExecutionID, relPath, dw); err == nil {
				if !dw.wrote && disp != "" {
					w.Header().Set("Content-Disposition", disp)
				}
				return
			}
			if dw.wrote {
				// A normal return would mark the truncated response complete.
				panic(http.ErrAbortHandler)
			}
		} else {
			if list, err := client.FilesList(r.Context(), job.ExecutionID, relPath); err == nil {
				writeJSON(w, http.StatusOK, list)
				return
			}
		}
	}

	c.serveLocalJobFiles(w, r, job, relPath, download)
}

func (c *Controller) serveLocalJobFiles(w http.ResponseWriter, r *http.Request, job *model.Job, relPath string, download bool) {
	cleanInput := filepath.ToSlash(strings.TrimSpace(relPath))
	if filepath.IsAbs(cleanInput) || cleanInput == ".." || strings.HasPrefix(cleanInput, "../") {
		writeJSONError(w, http.StatusBadRequest, "invalid path")
		return
	}

	// Candidate roots: Controller collected artifacts dir, and local job.OutputDir if present.
	artifactsDir := filepath.Join(c.cfg.DataDir, "artifacts", job.BatchID, job.ID)
	var baseDir, subRel string

	if cleanInput == "artifacts" || strings.HasPrefix(cleanInput, "artifacts/") {
		subRel = strings.TrimPrefix(strings.TrimPrefix(cleanInput, "artifacts"), "/")
		if info, err := os.Stat(artifactsDir); err == nil && info.IsDir() {
			baseDir = artifactsDir
		} else if job.OutputDir != "" {
			baseDir = job.OutputDir
			subRel = cleanInput
		}
	} else if job.OutputDir != "" {
		if info, err := os.Stat(job.OutputDir); err == nil && info.IsDir() {
			baseDir = job.OutputDir
			subRel = cleanInput
		}
	}
	if baseDir == "" {
		if info, err := os.Stat(artifactsDir); err == nil && info.IsDir() {
			baseDir = artifactsDir
			subRel = cleanInput
		}
	}
	if baseDir == "" {
		writeJSONError(w, http.StatusNotFound, "job files unavailable")
		return
	}

	targetPath, cleanRel, err := safeResolveLocalPath(baseDir, subRel)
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

	if download && info.IsDir() {
		writeJSONError(w, http.StatusBadRequest, "cannot download a directory as a file")
		return
	}

	if !info.IsDir() {
		if download {
			w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filepath.Base(targetPath)}))
		}
		http.ServeFile(w, r, targetPath)
		return
	}

	entries, err := os.ReadDir(targetPath)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]model.WorkerFileEntry, 0, len(entries))
	for _, entry := range entries {
		fi, err := entry.Info()
		if err != nil {
			continue
		}
		entryPath := entry.Name()
		if cleanRel != "" && cleanRel != "." {
			entryPath = filepath.ToSlash(filepath.Join(cleanRel, entry.Name()))
		}
		if baseDir == artifactsDir {
			entryPath = filepath.ToSlash(filepath.Join("artifacts", entryPath))
		}
		out = append(out, model.WorkerFileEntry{
			Name:      entry.Name(),
			Path:      entryPath,
			IsDir:     entry.IsDir(),
			SizeBytes: fi.Size(),
			ModTime:   fi.ModTime().UTC().Unix(),
		})
	}
	writeJSON(w, http.StatusOK, model.WorkerFilesListResponse{
		Path:    cleanInput,
		Entries: out,
	})
}

func safeResolveLocalPath(baseDir, relPath string) (string, string, error) {
	baseAbs, err := filepath.Abs(baseDir)
	if err != nil {
		return "", "", err
	}
	if baseReal, err := filepath.EvalSymlinks(baseAbs); err == nil {
		baseAbs = baseReal
	}
	if relPath == "" || relPath == "." {
		return baseAbs, ".", nil
	}
	if filepath.IsAbs(relPath) {
		return "", "", errors.New("path must be relative")
	}
	cleanRel := filepath.Clean(relPath)
	if cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(filepath.Separator)) {
		return "", "", errors.New("path traversal denied")
	}
	targetAbs, err := filepath.Abs(filepath.Join(baseAbs, cleanRel))
	if err != nil {
		return "", "", err
	}
	if targetReal, err := filepath.EvalSymlinks(targetAbs); err == nil {
		targetAbs = targetReal
	}
	relCheck, err := filepath.Rel(baseAbs, targetAbs)
	if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", "", errors.New("path escapes directory")
	}
	return targetAbs, cleanRel, nil
}
