package worker

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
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
	if req.DiskGuard.Enabled && (req.DiskGuard.Validate() != nil || model.ValidateDiskPaths(req.ExtraDiskPaths) != nil) {
		writeJSONError(w, http.StatusBadRequest, "invalid disk guard")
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
	for name, raw := range req.DepOutputs {
		dir, err := s.resolveWorkerPath(caller, raw)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid dep_outputs[%q]: %v", name, err))
			return
		}
		req.DepOutputs[name] = dir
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
		owner:       caller,
		reportToken: randomReportToken(),
		req:         req,
		logPath:     filepath.Join(req.OutputDir, "output.log"),
		metricsPath: filepath.Join(req.OutputDir, "metrics.jsonl"),
		doneCh:      make(chan struct{}),
	}

	if low := ex.lowDisk(); low != nil {
		writeJSONError(w, http.StatusConflict, "insufficient disk space on "+low.Path)
		return
	}
	if err := s.reserveExecution(ex); err != nil {
		writeJSONError(w, http.StatusConflict, err.Error())
		return
	}
	started, err := s.startExecution(ex)
	if err != nil {
		ex.cleanup()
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
	go ex.wait()
	writeJSON(w, http.StatusCreated, started)
}

// Reserve before performing blocking filesystem or process I/O.
func (s *Server) reserveExecution(ex *execution) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	req := ex.req
	if _, exists := s.execs[req.ExecutionID]; exists {
		return errors.New("execution_id already exists")
	}
	if s.syncingLocked(req.WorkDir) || s.syncingLocked(req.OutputDir) {
		return errors.New("work_dir is being synchronized")
	}
	runningCPU := 0
	for _, existing := range s.execs {
		existing.mu.Lock()
		done := existing.done
		existing.mu.Unlock()
		if done {
			continue
		}
		if existing.req.OutputDir == req.OutputDir {
			return errOutputDirLocked
		}
		if len(existing.req.GPUs) == 0 {
			runningCPU++
		}
		for _, id := range existing.req.GPUs {
			if slices.Contains(req.GPUs, id) {
				return errors.New("requested GPU is busy")
			}
		}
	}
	if len(req.GPUs) == 0 && runningCPU >= s.cfg.MaxCPUJobs {
		return errors.New("CPU slots are busy")
	}
	s.execs[req.ExecutionID] = ex
	return nil
}

func (ex *execution) cleanup() {
	if ex.logFile != nil {
		_ = ex.logFile.Close()
	}
	if ex.pythonDir != "" {
		_ = os.RemoveAll(ex.pythonDir)
	}
	if ex.tmpDir != "" {
		_ = os.RemoveAll(ex.tmpDir)
	}
	releaseLockFile(ex.lockFile)
}

func (s *Server) startExecution(ex *execution) (*model.WorkerExecResponse, error) {
	req := ex.req
	if err := os.MkdirAll(req.OutputDir, 0o755); err != nil {
		return nil, fmt.Errorf("mkdir output_dir: %w", err)
	}
	if err := os.MkdirAll(req.ArtifactsDir, 0o755); err != nil {
		return nil, fmt.Errorf("mkdir artifacts_dir: %w", err)
	}
	var err error
	ex.lockFile, err = acquireLockFile(filepath.Join(req.OutputDir, ".tarmac.lock"))
	if err != nil {
		return nil, err
	}
	ex.logFile, err = os.OpenFile(ex.logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open log file: %w", err)
	}
	if info, err := os.Stat(ex.metricsPath); err == nil {
		ex.metricsStart = info.Size()
	}
	ex.tmpDir, err = s.prepareTmpDir(ex.owner)
	if err != nil {
		return nil, fmt.Errorf("prepare tmp dir: %w", err)
	}
	var runtimeCacheDir string
	if req.RestrictWrites {
		runtimeCacheDir, err = s.prepareRuntimeCacheDir(ex.owner)
		if err != nil {
			return nil, fmt.Errorf("prepare runtime cache dir: %w", err)
		}
	}
	if req.InjectPython {
		ex.pythonDir, err = preparePython()
		if err != nil {
			return nil, fmt.Errorf("prepare Python SDK: %w", err)
		}
	}
	var writableDirs []string
	if req.RestrictWrites {
		writableDirs = collectWritableDirs(req, ex.tmpDir, runtimeCacheDir)
		if runtime.GOOS != "linux" {
			_, _ = fmt.Fprintln(ex.logFile, "[tarmac] warning: write restriction is only supported on Linux; running unrestricted")
		}
	}
	cmd, err := buildJobCmd(req, writableDirs)
	if err != nil {
		return nil, fmt.Errorf("build job command: %w", err)
	}
	if req.WorkDir != "" {
		cmd.Dir = req.WorkDir
	}
	configureProcessGroup(cmd)
	cmd.Env = buildEnv(req, s.ListenAddr(), ex.pythonDir, ex.tmpDir, runtimeCacheDir, ex.reportToken)
	cmd.Stdout = ex.logFile
	cmd.Stderr = ex.logFile

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start subprocess: %w", err)
	}

	pid := cmd.Process.Pid
	pgid := resolveProcessGroupID(pid)
	ex.mu.Lock()
	ex.cmd = cmd
	ex.pgid = pgid
	ex.startedAt = model.NowUnix()
	ex.mu.Unlock()
	return &model.WorkerExecResponse{ExecutionID: req.ExecutionID, PID: pid, StartedAt: ex.startedAt}, nil
}

func (ex *execution) wait() {
	err := ex.cmd.Wait()
	finishedAt := model.NowUnix()
	ex.mu.Lock()
	ex.cmd = nil
	close(ex.doneCh)
	trip, diskTrip := ex.vramTrip, ex.diskTrip
	guarded := trip != nil || diskTrip != nil
	cancelled := ex.cancelled && !guarded
	ex.mu.Unlock()
	if trip != nil {
		_, _ = fmt.Fprintln(ex.logFile, "\n[tarmac]", trip.Reason())
	} else if diskTrip != nil {
		_, _ = fmt.Fprintln(ex.logFile, "\n[tarmac]", diskTrip.Reason())
	}
	exitCode := 0
	sigName := ""
	errMsg := ""
	if err != nil {
		errMsg = err.Error()
		exitCode, sigName = extractExitStatus(err)
	}

	oomSuspected := !guarded && isOOMExit(cancelled, exitCode, sigName)
	writeRestricted := !guarded && ex.req.RestrictWrites && !cancelled && !oomSuspected && exitCode != 0 && logHasPermissionDenied(ex.logPath)
	info := &model.WorkerExitInfo{
		ExecutionID:     ex.req.ExecutionID,
		ExitCode:        exitCode,
		Signal:          sigName,
		VRAMTrip:        trip,
		DiskTrip:        diskTrip,
		OOMSuspected:    oomSuspected,
		WriteRestricted: writeRestricted,
		Cancelled:       cancelled,
		Error:           errMsg,
		FinishedAt:      finishedAt,
	}
	if data, mErr := json.MarshalIndent(info, "", "  "); mErr == nil {
		_ = os.WriteFile(filepath.Join(ex.req.OutputDir, "exit.json"), data, 0o644)
	}
	ex.cleanup()
	ex.mu.Lock()
	ex.exitInfo = info
	ex.finishedAt = finishedAt
	ex.done = true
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
	if ex.cmd == nil && ex.startedAt == 0 && !ex.done {
		ex.mu.Unlock()
		writeJSONError(w, http.StatusConflict, "execution is still starting")
		return
	}
	if ex.cmd == nil {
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
