package worker

import (
	"bufio"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/gpu"
	"github.com/ZiyuZ/Tarmac/internal/model"
)

const (
	defaultCancelGracePeriod = 5 * time.Second
	defaultLogLimit          = 65536
	maxLogLimit              = 4 * 1024 * 1024
)

// Config configures the Worker HTTP server.
type Config struct {
	ListenAddr        string
	Token             string
	DataDir           string
	NvidiaSMI         string
	Version           string
	CancelGracePeriod time.Duration
	GPUDetector       *gpu.Detector
}

type execution struct {
	mu           sync.Mutex
	req          model.WorkerExecRequest
	artifactsDir string
	logPath      string
	metricsPath  string
	exitPath     string
	lockFile     *os.File
	cmd          *exec.Cmd
	pid          int
	pgid         int
	startedAt    int64
	finishedAt   int64
	done         bool
	cancelled    bool
	exitInfo     *model.WorkerExitInfo
	latestReport *model.WorkerReportRequest
	doneCh       chan struct{}
}

// Server implements the Tarmac Worker HTTP API and subprocess lifecycle.
type Server struct {
	cfg        Config
	detector   *gpu.Detector
	cpu        *cpuSampler
	httpServer *http.Server
	mux        *http.ServeMux

	mu         sync.RWMutex
	listenAddr string
	execs      map[string]*execution
	ackedDirs  map[string]string
}

// NewServer creates a new Worker Server with the given configuration.
func NewServer(cfg Config) (*Server, error) {
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = "127.0.0.1:0"
	}
	if cfg.Token == "" {
		return nil, fmt.Errorf("%w: worker token is required", model.ErrInvalidInput)
	}
	if cfg.DataDir == "" {
		cfg.DataDir = os.TempDir()
	}
	if cfg.Version == "" {
		cfg.Version = "dev"
	}
	if cfg.CancelGracePeriod <= 0 {
		cfg.CancelGracePeriod = defaultCancelGracePeriod
	}
	det := cfg.GPUDetector
	if det == nil {
		det = gpu.NewDetector(cfg.NvidiaSMI, gpu.DefaultExternalBusyThresholdMB)
	}

	s := &Server{
		cfg:        cfg,
		detector:   det,
		cpu:        &cpuSampler{},
		listenAddr: cfg.ListenAddr,
		execs:      make(map[string]*execution),
		ackedDirs:  make(map[string]string),
	}
	s.mux = s.routes()
	s.httpServer = &http.Server{
		Handler:           s.mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	return s, nil
}

// Handler returns the HTTP handler (useful for testing).
func (s *Server) Handler() http.Handler {
	return s.mux
}

// ListenAddr returns the actual bound address of the server.
func (s *Server) ListenAddr() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.listenAddr
}

// Start binds the TCP listener and serves HTTP requests until Shutdown is called.
func (s *Server) Start(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", s.cfg.ListenAddr, err)
	}
	s.mu.Lock()
	s.listenAddr = ln.Addr().String()
	s.mu.Unlock()

	errCh := make(chan error, 1)
	go func() {
		if err := s.httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.httpServer.Shutdown(shutCtx)
		return ctx.Err()
	case err := <-errCh:
		return err
	}
}

// Shutdown gracefully stops the HTTP server.
func (s *Server) Shutdown(ctx context.Context) error {
	return s.httpServer.Shutdown(ctx)
}

func (s *Server) routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.withAuth(s.handleHealth))
	mux.HandleFunc("GET /status", s.withAuth(s.handleStatus))
	mux.HandleFunc("POST /exec", s.withAuth(s.handleExec))
	mux.HandleFunc("POST /cancel/{exec_id}", s.withAuth(s.handleCancel))
	mux.HandleFunc("GET /logs/{exec_id}", s.withAuth(s.handleLogs))
	mux.HandleFunc("GET /files/{exec_id}", s.withAuth(s.handleFiles))
	mux.HandleFunc("GET /metrics/{exec_id}", s.withAuth(s.handleGetMetrics))
	mux.HandleFunc("POST /ack/{exec_id}", s.withAuth(s.handleAck))
	mux.HandleFunc("POST /sync/plan", s.withAuth(s.handleSyncPlan))
	mux.HandleFunc("POST /sync/apply", s.withAuth(s.handleSyncApply))

	// /report/{exec_id} is intentionally unauthenticated for local job subprocesses.
	mux.HandleFunc("POST /report/{exec_id}", s.handleReport)
	return mux
}

func (s *Server) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		const prefix = "Bearer "
		if !strings.HasPrefix(auth, prefix) {
			writeJSONError(w, http.StatusUnauthorized, "missing bearer token")
			return
		}
		token := strings.TrimPrefix(auth, prefix)
		if subtle.ConstantTimeCompare([]byte(token), []byte(s.cfg.Token)) != 1 {
			writeJSONError(w, http.StatusUnauthorized, "invalid bearer token")
			return
		}
		next(w, r)
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	hostname, _ := os.Hostname()
	writeJSON(w, http.StatusOK, model.WorkerHealthResponse{
		Version:  s.cfg.Version,
		Hostname: hostname,
		Arch:     runtime.GOARCH,
		PID:      os.Getpid(),
	})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	activeOwners := make(map[string]string)
	var running []model.WorkerExecSummary
	var completed []model.WorkerExecSummary

	s.mu.RLock()
	for _, ex := range s.execs {
		ex.mu.Lock()
		summary := ex.summaryLocked()
		if !ex.done {
			running = append(running, summary)
			for _, g := range ex.req.GPUs {
				activeOwners[g] = ex.req.JobID
			}
		} else {
			completed = append(completed, summary)
		}
		ex.mu.Unlock()
	}
	s.mu.RUnlock()

	sort.Slice(running, func(i, j int) bool { return running[i].StartedAt < running[j].StartedAt })
	sort.Slice(completed, func(i, j int) bool { return completed[i].StartedAt < completed[j].StartedAt })

	gpus, err := s.detector.Detect(r.Context(), activeOwners)
	if err != nil {
		gpus = []model.GPUInfo{}
	}

	memUsedMB, memTotalMB := readMemInfoMB()
	diskFree, diskTotal := readDiskGB(s.cfg.DataDir)
	hostname, _ := os.Hostname()
	writeJSON(w, http.StatusOK, model.WorkerStatusResponse{
		GPUs:        gpus,
		DiskFreeGB:  diskFree,
		DiskTotalGB: diskTotal,
		CPUPercent:  s.cpu.Sample(),
		MemUsedMB:   memUsedMB,
		MemTotalMB:  memTotalMB,
		OSInfo:      readOSInfo(),
		Hostname:    hostname,
		Running:     running,
		Completed:   completed,
	})
}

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
	if req.ArtifactsDir == "" {
		req.ArtifactsDir = filepath.Join(req.OutputDir, "artifacts")
	}

	s.mu.Lock()
	if _, exists := s.execs[req.ExecutionID]; exists {
		s.mu.Unlock()
		writeJSONError(w, http.StatusConflict, "execution_id already exists")
		return
	}

	if err := os.MkdirAll(req.OutputDir, 0o755); err != nil {
		s.mu.Unlock()
		writeJSONError(w, http.StatusInternalServerError, fmt.Sprintf("mkdir output_dir: %v", err))
		return
	}
	if err := os.MkdirAll(req.ArtifactsDir, 0o755); err != nil {
		s.mu.Unlock()
		writeJSONError(w, http.StatusInternalServerError, fmt.Sprintf("mkdir artifacts_dir: %v", err))
		return
	}

	lockPath := filepath.Join(req.OutputDir, ".tarmac.lock")
	lockFile, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		s.mu.Unlock()
		writeJSONError(w, http.StatusInternalServerError, fmt.Sprintf("open lock file: %v", err))
		return
	}
	if err := syscall.Flock(int(lockFile.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = lockFile.Close()
		s.mu.Unlock()
		writeJSONError(w, http.StatusConflict, fmt.Sprintf("output_dir is locked by another execution: %v", err))
		return
	}

	logPath := filepath.Join(req.OutputDir, "output.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		_ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)
		_ = lockFile.Close()
		s.mu.Unlock()
		writeJSONError(w, http.StatusInternalServerError, fmt.Sprintf("open log file: %v", err))
		return
	}

	cmd := buildSubprocessCmd(req.Command)
	if req.WorkDir != "" {
		cmd.Dir = req.WorkDir
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Env = s.buildEnv(req, s.listenAddr)
	cmd.Stdout = logFile
	cmd.Stderr = logFile

	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		_ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)
		_ = lockFile.Close()
		s.mu.Unlock()
		writeJSONError(w, http.StatusInternalServerError, fmt.Sprintf("start subprocess: %v", err))
		return
	}

	pid := cmd.Process.Pid
	pgid, err := syscall.Getpgid(pid)
	if err != nil {
		pgid = pid
	}

	now := model.NowUnix()
	ex := &execution{
		req:          req,
		artifactsDir: req.ArtifactsDir,
		logPath:      logPath,
		metricsPath:  filepath.Join(req.OutputDir, "metrics.jsonl"),
		exitPath:     filepath.Join(req.OutputDir, "exit.json"),
		lockFile:     lockFile,
		cmd:          cmd,
		pid:          pid,
		pgid:         pgid,
		startedAt:    now,
		doneCh:       make(chan struct{}),
	}
	s.execs[req.ExecutionID] = ex
	s.mu.Unlock()

	go s.waitExecution(ex, logFile)

	writeJSON(w, http.StatusCreated, model.WorkerExecResponse{
		ExecutionID: req.ExecutionID,
		PID:         pid,
		StartedAt:   now,
	})
}

func buildSubprocessCmd(command []string) *exec.Cmd {
	if len(command) == 1 {
		return exec.Command("bash", "-lc", command[0])
	}
	args := make([]string, 0, len(command)+3)
	args = append(args, "-lc", `exec "$@"`, "_")
	args = append(args, command...)
	return exec.Command("bash", args...)
}

func (s *Server) buildEnv(req model.WorkerExecRequest, listenAddr string) []string {
	envMap := make(map[string]string)
	for _, entry := range os.Environ() {
		if k, v, ok := strings.Cut(entry, "="); ok {
			envMap[k] = v
		}
	}

	// Default PYTHONUNBUFFERRED=1 (user env can override).
	envMap["PYTHONUNBUFFERED"] = "1"
	for k, v := range req.Env {
		envMap[k] = v
	}

	// Tarmac-managed GPU & protocol variables.
	envMap["CUDA_DEVICE_ORDER"] = "PCI_BUS_ID"
	if len(req.GPUs) == 0 {
		envMap["CUDA_VISIBLE_DEVICES"] = ""
	} else {
		envMap["CUDA_VISIBLE_DEVICES"] = strings.Join(req.GPUs, ",")
	}
	envMap["TARMAC_JOB_ID"] = req.JobID
	envMap["TARMAC_JOB_NAME"] = req.JobName
	envMap["TARMAC_BATCH_ID"] = req.BatchID
	envMap["TARMAC_OUTPUT_DIR"] = req.OutputDir
	envMap["TARMAC_ARTIFACTS_DIR"] = req.ArtifactsDir
	envMap["TARMAC_REPORT_URL"] = fmt.Sprintf("http://%s/report/%s", listenAddr, req.ExecutionID)

	out := make([]string, 0, len(envMap))
	for k, v := range envMap {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}

func (s *Server) waitExecution(ex *execution, logFile *os.File) {
	err := ex.cmd.Wait()
	_ = logFile.Close()

	finishedAt := model.NowUnix()
	exitCode := 0
	sigName := ""
	errMsg := ""

	if err != nil {
		errMsg = err.Error()
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok {
				if ws.Signaled() {
					sig := ws.Signal()
					sigName = sig.String()
					exitCode = 128 + int(sig)
				} else {
					exitCode = ws.ExitStatus()
				}
			} else {
				exitCode = exitErr.ExitCode()
			}
		} else {
			exitCode = 1
		}
	}

	ex.mu.Lock()
	cancelled := ex.cancelled
	oomSuspected := !cancelled && (exitCode == 137 || sigName == syscall.SIGKILL.String())
	info := &model.WorkerExitInfo{
		ExecutionID:  ex.req.ExecutionID,
		ExitCode:     exitCode,
		Signal:       sigName,
		OOMSuspected: oomSuspected,
		Cancelled:    cancelled,
		Error:        errMsg,
		FinishedAt:   finishedAt,
	}
	ex.exitInfo = info
	ex.finishedAt = finishedAt
	ex.done = true

	if data, mErr := json.MarshalIndent(info, "", "  "); mErr == nil {
		_ = os.WriteFile(ex.exitPath, data, 0o644)
	}

	if ex.lockFile != nil {
		_ = syscall.Flock(int(ex.lockFile.Fd()), syscall.LOCK_UN)
		_ = ex.lockFile.Close()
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
		_ = syscall.Kill(-pgid, syscall.SIGTERM)
	}

	grace := s.cfg.CancelGracePeriod
	go func() {
		timer := time.NewTimer(grace)
		defer timer.Stop()
		select {
		case <-doneCh:
			return
		case <-timer.C:
			if pgid > 0 {
				_ = syscall.Kill(-pgid, syscall.SIGKILL)
			}
		}
	}()

	writeJSON(w, http.StatusAccepted, map[string]any{"status": "cancelling", "execution_id": execID})
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	execID := r.PathValue("exec_id")
	logPath, done, ok := s.resolveLogPath(execID)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "execution not found")
		return
	}

	offset := int64(0)
	if raw := r.URL.Query().Get("offset"); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v < 0 {
			writeJSONError(w, http.StatusBadRequest, "invalid offset")
			return
		}
		offset = v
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

	f, err := os.Open(logPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSON(w, http.StatusOK, model.WorkerLogsResponse{Data: "", NextOffset: offset, EOF: done})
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
	size := st.Size()
	if offset > size {
		offset = size
	}

	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		writeJSONError(w, http.StatusInternalServerError, fmt.Sprintf("seek log: %v", err))
		return
	}

	buf := make([]byte, limit)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		writeJSONError(w, http.StatusInternalServerError, fmt.Sprintf("read log: %v", err))
		return
	}

	nextOffset := offset + int64(n)
	eof := done && nextOffset >= size
	writeJSON(w, http.StatusOK, model.WorkerLogsResponse{
		Data:       string(buf[:n]),
		NextOffset: nextOffset,
		EOF:        eof,
	})
}

func (s *Server) handleFiles(w http.ResponseWriter, r *http.Request) {
	execID := r.PathValue("exec_id")
	baseDir, ok := s.resolveOutputDir(execID)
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
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filepath.Base(targetPath)))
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

func (s *Server) handleReport(w http.ResponseWriter, r *http.Request) {
	execID := r.PathValue("exec_id")
	ex, ok := s.getExec(execID)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "execution not found")
		return
	}

	var report model.WorkerReportRequest
	if err := json.NewDecoder(r.Body).Decode(&report); err != nil {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid json: %v", err))
		return
	}

	phase := strings.TrimSpace(report.Phase)
	if phase == "" {
		phase = "train"
	}
	record := struct {
		Timestamp int64              `json:"timestamp"`
		Phase     string             `json:"phase,omitempty"`
		Step      *float64           `json:"step,omitempty"`
		Percent   *float64           `json:"percent,omitempty"`
		Message   string             `json:"message,omitempty"`
		Metrics   map[string]float64 `json:"metrics,omitempty"`
	}{
		Timestamp: model.NowUnix(),
		Phase:     phase,
		Step:      report.Step,
		Percent:   report.Percent,
		Message:   report.Message,
		Metrics:   report.Metrics,
	}
	line, err := json.Marshal(record)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	ex.mu.Lock()
	ex.latestReport = &report
	f, err := os.OpenFile(ex.metricsPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err == nil {
		_, err = f.Write(append(line, '\n'))
		_ = f.Close()
	}
	ex.mu.Unlock()

	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, fmt.Sprintf("write metrics: %v", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleGetMetrics(w http.ResponseWriter, r *http.Request) {
	execID := r.PathValue("exec_id")
	ex, ok := s.getExec(execID)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "execution not found")
		return
	}

	ex.mu.Lock()
	metricsPath := ex.metricsPath
	ex.mu.Unlock()

	f, err := os.Open(metricsPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeJSON(w, http.StatusOK, []json.RawMessage{})
			return
		}
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer f.Close()

	var items []json.RawMessage
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line != "" {
			items = append(items, json.RawMessage(line))
		}
	}
	if items == nil {
		items = []json.RawMessage{}
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleAck(w http.ResponseWriter, r *http.Request) {
	execID := r.PathValue("exec_id")

	s.mu.Lock()
	defer s.mu.Unlock()
	ex, ok := s.execs[execID]
	if !ok {
		writeJSONError(w, http.StatusNotFound, "execution not found")
		return
	}
	ex.mu.Lock()
	done := ex.done
	ex.mu.Unlock()
	if !done {
		writeJSONError(w, http.StatusConflict, "execution is still running")
		return
	}
	s.ackedDirs[execID] = ex.req.OutputDir
	delete(s.execs, execID)
	writeJSON(w, http.StatusOK, map[string]any{"acked": execID})
}

func (s *Server) resolveOutputDir(execID string) (string, bool) {
	s.mu.RLock()
	ex, ok := s.execs[execID]
	ackedDir, ackedOK := s.ackedDirs[execID]
	s.mu.RUnlock()
	if ok {
		ex.mu.Lock()
		dir := ex.req.OutputDir
		ex.mu.Unlock()
		return dir, true
	}
	if ackedOK {
		return ackedDir, true
	}
	return "", false
}

func (s *Server) resolveLogPath(execID string) (string, bool, bool) {
	s.mu.RLock()
	ex, ok := s.execs[execID]
	ackedDir, ackedOK := s.ackedDirs[execID]
	s.mu.RUnlock()
	if ok {
		ex.mu.Lock()
		p := ex.logPath
		done := ex.done
		ex.mu.Unlock()
		return p, done, true
	}
	if ackedOK {
		return filepath.Join(ackedDir, "output.log"), true, true
	}
	return "", false, false
}

func (s *Server) getExec(execID string) (*execution, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ex, ok := s.execs[execID]
	return ex, ok
}

func (ex *execution) summaryLocked() model.WorkerExecSummary {
	s := model.WorkerExecSummary{
		ExecutionID: ex.req.ExecutionID,
		JobID:       ex.req.JobID,
		BatchID:     ex.req.BatchID,
		JobName:     ex.req.JobName,
		GPUs:        ex.req.GPUs,
		Status:      "running",
		StartedAt:   ex.startedAt,
		OutputDir:   ex.req.OutputDir,
	}
	if ex.done && ex.exitInfo != nil {
		s.Status = "completed"
		s.FinishedAt = ex.finishedAt
		code := ex.exitInfo.ExitCode
		s.ExitCode = &code
		s.Signal = ex.exitInfo.Signal
		s.OOMSuspect = ex.exitInfo.OOMSuspected
		s.Cancelled = ex.exitInfo.Cancelled
	}
	return s
}

func diskFreeGB(dir string) float64 {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(dir, &stat); err != nil {
		return 0
	}
	freeBytes := float64(stat.Bavail) * float64(stat.Bsize)
	return freeBytes / (1024 * 1024 * 1024)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
