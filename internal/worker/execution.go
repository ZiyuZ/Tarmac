package worker

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func (s *Server) handleExec(w http.ResponseWriter, r *http.Request) {
	var req model.WorkerExecRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid json: %v", err))
		return
	}
	if req.ExecutionID == "" || req.JobID == "" || len(req.Command) == 0 || req.OutputDir == "" {
		writeJSONError(w, http.StatusBadRequest, "execution_id, job_id, command, and output_dir are required")
		return
	}
	if guard := req.VRAMGuard; guard != nil && guard.Enabled && guard.Validate() != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid VRAM guard")
		return
	}
	if !model.ValidReportDigits(req.ReportSignificantDigits) {
		writeJSONError(w, http.StatusBadRequest, "report_significant_digits must be 0 or between 3 and 12")
		return
	}
	caller := callerOwner(r.Context())
	outDir, err := s.resolveWorkerPath(caller, req.OutputDir)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid output_dir: %v", err))
		return
	}
	req.OutputDir = outDir
	if req.ArtifactsDir == "" {
		req.ArtifactsDir = filepath.Join(req.OutputDir, "artifacts")
	} else {
		artDir, err := s.resolveWorkerPath(caller, req.ArtifactsDir)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid artifacts_dir: %v", err))
			return
		}
		req.ArtifactsDir = artDir
	}
	if req.WorkDir != "" {
		workDir, err := s.workspacePath(caller, req.WorkDir)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid work_dir: %v", err))
			return
		}
		req.WorkDir = workDir
	}
	if len(req.DepOutputs) > 0 {
		resolvedDeps := make(map[string]string, len(req.DepOutputs))
		for depName, rawDir := range req.DepOutputs {
			depDir, err := s.resolveWorkerPath(caller, rawDir)
			if err != nil {
				writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid dep_outputs[%q]: %v", depName, err))
				return
			}
			resolvedDeps[depName] = depDir
		}
		req.DepOutputs = resolvedDeps
	}

	s.resourceMu.RLock()
	defer s.resourceMu.RUnlock()
	if err := s.prepareResources(r.Context(), caller, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("prepare resources: %v", err))
		return
	}
	if r.Context().Err() != nil {
		return
	}

	ex := &execution{
		owner:        caller,
		reportToken:  randomReportToken(),
		req:          req,
		artifactsDir: req.ArtifactsDir,
		logPath:      filepath.Join(req.OutputDir, "output.log"),
		metricsPath:  filepath.Join(req.OutputDir, "metrics.jsonl"),
		exitPath:     filepath.Join(req.OutputDir, "exit.json"),
		doneCh:       make(chan struct{}),
	}

	// Reserve execution slot in memory before performing blocking filesystem/process I/O.
	s.mu.Lock()
	if _, exists := s.execs[req.ExecutionID]; exists {
		s.mu.Unlock()
		writeJSONError(w, http.StatusConflict, "execution_id already exists")
		return
	}
	if s.syncingLocked(req.WorkDir) || s.syncingLocked(req.OutputDir) {
		s.mu.Unlock()
		writeJSONError(w, http.StatusConflict, "work_dir is being synchronized")
		return
	}
	for _, existing := range s.execs {
		existing.mu.Lock()
		sameDir := !existing.done && existing.req.OutputDir == req.OutputDir
		existing.mu.Unlock()
		if sameDir {
			s.mu.Unlock()
			writeJSONError(w, http.StatusConflict, errOutputDirLocked.Error())
			return
		}
	}
	if !s.canStartLocked(req) {
		s.mu.Unlock()
		writeJSONError(w, http.StatusConflict, "requested GPU or CPU slot is busy")
		return
	}
	listenAddr := s.listenAddr
	s.execs[req.ExecutionID] = ex
	s.mu.Unlock()

	logFile, err := s.startExecution(ex, listenAddr)
	if err != nil {
		s.mu.Lock()
		delete(s.execs, req.ExecutionID)
		s.mu.Unlock()
		if errors.Is(err, errOutputDirLocked) {
			writeJSONError(w, http.StatusConflict, err.Error())
		} else {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}

	ex.mu.Lock()
	pid, startedAt := ex.pid, ex.startedAt
	ex.mu.Unlock()

	go s.waitExecution(ex, logFile)

	writeJSON(w, http.StatusCreated, model.WorkerExecResponse{
		ExecutionID: req.ExecutionID,
		PID:         pid,
		StartedAt:   startedAt,
	})
}

func (s *Server) canStartLocked(req model.WorkerExecRequest) bool {
	busyGPUs := make(map[string]bool)
	runningCPU := 0
	for _, ex := range s.execs {
		ex.mu.Lock()
		if !ex.done {
			if len(ex.req.GPUs) == 0 {
				runningCPU++
			} else {
				for _, g := range ex.req.GPUs {
					busyGPUs[g] = true
				}
			}
		}
		ex.mu.Unlock()
	}
	if len(req.GPUs) == 0 {
		return s.cfg.MaxCPUJobs <= 0 || runningCPU < s.cfg.MaxCPUJobs
	}
	for _, g := range req.GPUs {
		if busyGPUs[g] {
			return false
		}
	}
	return true
}

func (s *Server) startExecution(ex *execution, listenAddr string) (*os.File, error) {
	req := ex.req
	if err := os.MkdirAll(req.OutputDir, 0o755); err != nil {
		return nil, fmt.Errorf("mkdir output_dir: %w", err)
	}
	if err := os.MkdirAll(req.ArtifactsDir, 0o755); err != nil {
		return nil, fmt.Errorf("mkdir artifacts_dir: %w", err)
	}
	lockFile, err := acquireLockFile(filepath.Join(req.OutputDir, ".tarmac.lock"))
	if err != nil {
		return nil, err
	}
	logFile, err := os.OpenFile(ex.logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		releaseLockFile(lockFile)
		return nil, fmt.Errorf("open log file: %w", err)
	}
	if info, err := os.Stat(ex.metricsPath); err == nil {
		ex.metricsStart = info.Size()
	}
	tmpDir, err := s.prepareTmpDir(ex.owner)
	if err != nil {
		_ = logFile.Close()
		releaseLockFile(lockFile)
		return nil, fmt.Errorf("prepare tmp dir: %w", err)
	}
	ex.tmpDir = tmpDir

	var runtimeCacheDir string
	if req.RestrictWrites {
		runtimeCacheDir, err = s.prepareRuntimeCacheDir(ex.owner)
		if err != nil {
			ex.cleanupTmp()
			_ = logFile.Close()
			releaseLockFile(lockFile)
			return nil, fmt.Errorf("prepare runtime cache dir: %w", err)
		}
	}
	if req.InjectPython {
		dir, err := preparePython()
		if err != nil {
			ex.cleanupTmp()
			_ = logFile.Close()
			releaseLockFile(lockFile)
			return nil, fmt.Errorf("prepare Python SDK: %w", err)
		}
		ex.pythonDir = dir
	}
	var writableDirs []string
	if req.RestrictWrites {
		writableDirs = collectWritableDirs(req, ex.tmpDir, runtimeCacheDir)
		if runtime.GOOS != "linux" {
			_, _ = fmt.Fprintln(logFile, "[tarmac] warning: write restriction is only supported on Linux; running unrestricted")
		}
	}
	cmd, err := buildJobCmd(req, writableDirs)
	if err != nil {
		ex.cleanupPython()
		ex.cleanupTmp()
		_ = logFile.Close()
		releaseLockFile(lockFile)
		return nil, fmt.Errorf("build job command: %w", err)
	}
	if req.WorkDir != "" {
		cmd.Dir = req.WorkDir
	}
	configureProcessGroup(cmd)
	cmd.Env = buildEnv(req, listenAddr, ex.pythonDir, ex.tmpDir, runtimeCacheDir, ex.reportToken)
	cmd.Stdout = logFile
	cmd.Stderr = logFile

	if err := cmd.Start(); err != nil {
		ex.cleanupPython()
		ex.cleanupTmp()
		_ = logFile.Close()
		releaseLockFile(lockFile)
		return nil, fmt.Errorf("start subprocess: %w", err)
	}

	pid := cmd.Process.Pid
	pgid := resolveProcessGroupID(pid)

	ex.mu.Lock()
	ex.lockFile = lockFile
	ex.cmd = cmd
	ex.pid = pid
	ex.pgid = pgid
	ex.startedAt = model.NowUnix()
	ex.mu.Unlock()
	return logFile, nil
}

func (s *Server) waitExecution(ex *execution, logFile *os.File) {
	err := ex.cmd.Wait()
	ex.mu.Lock()
	ex.cmd = nil
	trip := ex.vramTrip
	ex.mu.Unlock()
	if trip != nil {
		_, _ = fmt.Fprintln(logFile, "\n[tarmac]", trip.Reason())
	}
	ex.cleanupPython()
	ex.cleanupTmp()
	_ = logFile.Close()

	finishedAt := model.NowUnix()
	exitCode := 0
	sigName := ""
	errMsg := ""
	if err != nil {
		errMsg = err.Error()
		exitCode, sigName = extractExitStatus(err)
	}

	ex.mu.Lock()
	cancelled := ex.cancelled && trip == nil
	oomSuspected := trip == nil && isOOMExit(cancelled, exitCode, sigName)
	writeRestricted := trip == nil && ex.req.RestrictWrites && !cancelled && !oomSuspected && exitCode != 0 && logHasPermissionDenied(ex.logPath)
	info := &model.WorkerExitInfo{
		ExecutionID:     ex.req.ExecutionID,
		ExitCode:        exitCode,
		Signal:          sigName,
		VRAMTrip:        trip,
		OOMSuspected:    oomSuspected,
		WriteRestricted: writeRestricted,
		Cancelled:       cancelled,
		Error:           errMsg,
		FinishedAt:      finishedAt,
	}
	ex.exitInfo = info
	ex.finishedAt = finishedAt
	ex.done = true
	if data, mErr := json.MarshalIndent(info, "", "  "); mErr == nil {
		_ = os.WriteFile(ex.exitPath, data, 0o644)
	}
	if ex.lockFile != nil {
		releaseLockFile(ex.lockFile)
		ex.lockFile = nil
	}
	close(ex.doneCh)
	ex.mu.Unlock()
}

func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	execID := r.PathValue("exec_id")
	ex, ok := s.getExec(execID)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "execution not found")
		return
	}
	if !canAccess(callerOwner(r.Context()), ex.owner) {
		writeJSONError(w, http.StatusForbidden, "forbidden")
		return
	}
	grace := s.cfg.CancelGracePeriod
	if raw := r.URL.Query().Get("grace_seconds"); raw != "" {
		secs, err := strconv.Atoi(raw)
		if err != nil || secs < 1 || secs > 300 {
			writeJSONError(w, http.StatusBadRequest, "grace_seconds must be between 1 and 300")
			return
		}
		grace = time.Duration(secs) * time.Second
	}

	ex.mu.Lock()
	if ex.done {
		ex.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"status": "already_completed"})
		return
	}
	ex.cancelled = true
	pgid := ex.pgid
	doneCh := ex.doneCh
	ex.mu.Unlock()

	if pgid > 0 {
		terminateProcessTree(pgid)
		go func() {
			timer := time.NewTimer(grace)
			defer timer.Stop()
			select {
			case <-doneCh:
			case <-timer.C:
				killProcessTree(pgid)
			}
		}()
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"status": "cancelling"})
}

func logHasPermissionDenied(logPath string) bool {
	f, err := os.Open(logPath)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() == 0 {
		return false
	}
	const maxTail = 32 * 1024
	start := max(int64(0), info.Size()-maxTail)
	buf := make([]byte, info.Size()-start)
	n, err := f.ReadAt(buf, start)
	if n == 0 && err != nil {
		return false
	}
	lower := strings.ToLower(string(buf[:n]))
	return strings.Contains(lower, "permission denied") || strings.Contains(lower, "read-only file system")
}
