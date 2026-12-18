package worker

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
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
	"time"

	"github.com/ZiyuZ/Tarmac/internal/gpu"
	"github.com/ZiyuZ/Tarmac/internal/logpage"
	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/python"
)

const (
	defaultCancelGracePeriod = 5 * time.Second
	defaultLogLimit          = 65536
	maxLogLimit              = 4 * 1024 * 1024
	maxReportBodyBytes       = 4 * 1024 * 1024
	maxReportBatchSize       = 256
)

var errOutputDirLocked = errors.New("output_dir is locked by another execution")

// Config configures the Worker HTTP server.
type Config struct {
	ListenAddr        string
	Token             string
	Password          string
	DataDir           string
	DiskPath          string
	NvidiaSMI         string
	Version           string
	MaxCPUJobs        int // <= 0 defaults to 1; set > 1 for concurrent CPU jobs
	CancelGracePeriod time.Duration
	GPUDetector       *gpu.Detector
}

type ackedRecord struct {
	logPath string
	dir     string
	owner   string
}

type execution struct {
	mu            sync.Mutex
	owner         string
	reportToken   string
	req           model.WorkerExecRequest
	artifactsDir  string
	pythonDir     string
	tmpDir        string
	logPath       string
	metricsPath   string
	metricsStart  int64
	exitPath      string
	lockFile      *os.File
	cmd           *exec.Cmd
	pid           int
	pgid          int
	queued        bool
	queuedAt      int64
	startedAt     int64
	finishedAt    int64
	done          bool
	cancelled     bool
	exitInfo      *model.WorkerExitInfo
	activity      model.ExecutionActivity
	previousTicks uint64
	doneCh        chan struct{}
}

// Server implements the Tarmac Worker HTTP API and subprocess lifecycle.
type Server struct {
	storageKey string
	cfg        Config
	detector   *gpu.Detector
	gpuCache   gpuCache
	cpu        *cpuSampler
	clients    *clientStore
	httpServer *http.Server
	mux        *http.ServeMux

	resourceMu sync.RWMutex // exclude deletion during upload and execution admission
	publishMu  sync.Mutex
	mu         sync.RWMutex
	listenAddr string
	execs      map[string]*execution
	queue      []*execution
	ackedDirs  map[string]ackedRecord
	syncDirs   map[string]bool // workspace reservations guarded by mu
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
	if cfg.DataDir == "~" || strings.HasPrefix(cfg.DataDir, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		cfg.DataDir = filepath.Join(home, strings.TrimPrefix(cfg.DataDir, "~"))
	}
	dir, err := filepath.Abs(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	cfg.DataDir = dir
	key, err := openStorage(dir)
	if err != nil {
		return nil, fmt.Errorf("open worker storage: %w", err)
	}
	if cfg.DiskPath == "" {
		cfg.DiskPath = cfg.DataDir
	}
	if cfg.Version == "" {
		cfg.Version = "dev"
	}
	if cfg.MaxCPUJobs <= 0 {
		cfg.MaxCPUJobs = 1
	}
	if cfg.CancelGracePeriod <= 0 {
		cfg.CancelGracePeriod = defaultCancelGracePeriod
	}
	det := cfg.GPUDetector
	if det == nil {
		det = gpu.NewDetector(cfg.NvidiaSMI)
	}

	s := &Server{
		storageKey: key,
		cfg:        cfg,
		detector:   det,
		cpu:        &cpuSampler{},
		clients:    newClientStore(cfg.DataDir),
		execs:      make(map[string]*execution),
		ackedDirs:  make(map[string]ackedRecord),
		syncDirs:   make(map[string]bool),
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

	probeCtx, stopProbe := context.WithCancel(ctx)
	defer stopProbe()
	timeout := s.detector.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	go s.monitorActivity(probeCtx)
	go s.gpuCache.run(probeCtx, 2*time.Second, timeout, s.detector.Detect)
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
	mux.HandleFunc("POST /enroll", s.handleEnroll)
	mux.HandleFunc("GET /health", s.withAuth(s.handleHealth))
	mux.HandleFunc("GET /status", s.withAuth(s.handleStatus))
	mux.HandleFunc("POST /resources/resolve", s.withAuth(s.handleResolveResources))
	mux.HandleFunc("POST /resources/delete-source", s.withAuth(s.handleDeleteSource))
	mux.HandleFunc("POST /resources/promote", s.withAuth(s.handlePromoteResource))
	mux.HandleFunc("POST /storage", s.withAuth(s.handleStorage))
	mux.HandleFunc("POST /purge", s.withAuth(s.handlePurgeOutput))
	mux.HandleFunc("POST /exec", s.withAuth(s.handleExec))
	for _, method := range []string{"GET", "PUT", "DELETE"} {
		mux.HandleFunc(method+" /resources", s.withAuth(s.handleResources))
	}
	mux.HandleFunc("POST /cancel/{exec_id}", s.withAuth(s.handleCancel))
	mux.HandleFunc("POST /queue/{exec_id}/reorder", s.withAuth(s.handleQueueReorder))
	mux.HandleFunc("GET /logs/{exec_id}", s.withAuth(s.handleLogs))
	mux.HandleFunc("GET /files/{exec_id}", s.withAuth(s.handleFiles))
	mux.HandleFunc("GET /metrics/{exec_id}", s.withAuth(s.handleGetMetrics))
	mux.HandleFunc("POST /ack/{exec_id}", s.withAuth(s.handleAck))
	mux.HandleFunc("POST /sync/plan", s.withAuth(s.handleSyncPlan))
	mux.HandleFunc("POST /sync/apply", s.withAuth(s.handleSyncApply))

	// /report/{exec_id} authenticates via the per-execution report token in TARMAC_REPORT_URL.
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
		owner := ""
		if subtle.ConstantTimeCompare([]byte(token), []byte(s.cfg.Token)) != 1 {
			enrolledOwner, ok := s.clients.lookupToken(token)
			if !ok {
				writeJSONError(w, http.StatusUnauthorized, "invalid bearer token")
				return
			}
			owner = enrolledOwner
		}
		next(w, r.WithContext(withCallerOwner(r.Context(), owner)))
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	hostname, _ := os.Hostname()
	s.mu.RLock()
	queuedCount := len(s.queue)
	runningCount, completedCount := 0, 0
	for _, ex := range s.execs {
		ex.mu.Lock()
		if ex.done {
			completedCount++
		} else if !ex.queued {
			runningCount++
		}
		ex.mu.Unlock()
	}
	s.mu.RUnlock()

	writeJSON(w, http.StatusOK, model.WorkerHealthResponse{
		ProtocolVersion: model.WorkerProtocolVersion,
		CompletedCount:  completedCount,
		Version:         s.cfg.Version,
		Hostname:        hostname,
		Arch:            runtime.GOARCH,
		PID:             os.Getpid(),
		Owner:           callerOwner(r.Context()),
		DataDir:         s.cfg.DataDir,
		MaxCPUJobs:      s.cfg.MaxCPUJobs,
		RunningCount:    runningCount,
		QueuedCount:     queuedCount,
	})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	caller := callerOwner(r.Context())
	activeOwners := make(map[string]string)
	var running []model.WorkerExecSummary
	var queued []model.WorkerExecSummary
	var completed []model.WorkerExecSummary

	s.mu.RLock()
	queuePos := make(map[string]int, len(s.queue))
	for idx, qex := range s.queue {
		queuePos[qex.req.ExecutionID] = idx
	}
	for _, ex := range s.execs {
		ex.mu.Lock()
		if !ex.done && !ex.queued {
			// Record GPU occupancy across ALL owners so every controller sees accurate GPU availability.
			for _, g := range ex.req.GPUs {
				activeOwners[g] = ex.req.JobID
			}
		}
		if canAccess(caller, ex.owner) {
			summary := ex.summaryLocked()
			switch {
			case ex.queued && !ex.done:
				summary.QueuePosition = queuePos[ex.req.ExecutionID]
				queued = append(queued, summary)
			case !ex.done:
				running = append(running, summary)
			default:
				completed = append(completed, summary)
			}
		}
		ex.mu.Unlock()
	}
	s.mu.RUnlock()

	sort.Slice(running, func(i, j int) bool { return running[i].StartedAt < running[j].StartedAt })
	sort.Slice(queued, func(i, j int) bool { return queued[i].QueuePosition < queued[j].QueuePosition })
	sort.Slice(completed, func(i, j int) bool { return completed[i].StartedAt < completed[j].StartedAt })

	gpus, sampledAt, probeErr := s.gpuCache.snapshot(activeOwners)

	memUsedMB, memTotalMB := readMemInfoMB()
	diskFree, diskTotal := readDiskGB(s.cfg.DiskPath)
	hostname, _ := os.Hostname()
	writeJSON(w, http.StatusOK, model.WorkerStatusResponse{
		StorageID:     s.storageID(caller),
		WorkerTime:    model.NowUnix(),
		GPUs:          gpus,
		GPUProbeError: probeErr, GPUSampledAt: sampledAt,
		DiskFreeGB:  diskFree,
		DiskTotalGB: diskTotal,
		CPUPercent:  s.cpu.Sample(),
		MemUsedMB:   memUsedMB,
		MemTotalMB:  memTotalMB,
		OSInfo:      readOSInfo(),
		Hostname:    hostname,
		Running:     running,
		Queued:      queued,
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
	if !model.ValidReportDigits(req.ReportSignificantDigits) {
		writeJSONError(w, http.StatusBadRequest, "report_significant_digits must be 0 or between 3 and 12")
		return
	}
	caller := callerOwner(r.Context())
	if err := s.checkStorage(caller, req.StorageID); err != nil {
		writeJSONError(w, http.StatusConflict, err.Error())
		return
	}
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
	// Reject concurrent execution targeting the exact same OutputDir as an active execution.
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

	now := model.NowUnix()
	ex := &execution{
		owner:        caller,
		reportToken:  randomReportToken(),
		req:          req,
		artifactsDir: req.ArtifactsDir,
		logPath:      filepath.Join(req.OutputDir, "output.log"),
		metricsPath:  filepath.Join(req.OutputDir, "metrics.jsonl"),
		exitPath:     filepath.Join(req.OutputDir, "exit.json"),
		queuedAt:     now,
		doneCh:       make(chan struct{}),
	}

	if s.canStartLocked(req) {
		logFile, err := s.startExecutionLocked(ex)
		if err != nil {
			s.mu.Unlock()
			if errors.Is(err, errOutputDirLocked) {
				writeJSONError(w, http.StatusConflict, err.Error())
			} else {
				writeJSONError(w, http.StatusInternalServerError, err.Error())
			}
			return
		}
		s.execs[req.ExecutionID] = ex
		pid := ex.pid
		startedAt := ex.startedAt
		s.mu.Unlock()

		go s.waitExecution(ex, logFile)

		writeJSON(w, http.StatusCreated, model.WorkerExecResponse{
			ExecutionID: req.ExecutionID,
			Status:      "running",
			PID:         pid,
			StartedAt:   startedAt,
		})
		return
	}

	ex.queued = true
	s.execs[req.ExecutionID] = ex
	s.queue = append(s.queue, ex)
	pos := len(s.queue) - 1
	s.mu.Unlock()

	writeJSON(w, http.StatusCreated, model.WorkerExecResponse{
		ExecutionID:   req.ExecutionID,
		Status:        "queued",
		QueuePosition: pos,
	})
}

// canStartLocked reports whether req can run immediately given currently running executions.
// Caller must hold s.mu.
func (s *Server) canStartLocked(req model.WorkerExecRequest) bool {
	busyGPUs := make(map[string]bool)
	runningCPU := 0
	for _, ex := range s.execs {
		ex.mu.Lock()
		if !ex.done && !ex.queued {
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

// startExecutionLocked prepares directories, acquires flock, and starts the subprocess.
// Caller must hold s.mu.
func (s *Server) startExecutionLocked(ex *execution) (*os.File, error) {
	req := ex.req
	if ex.queued {
		if err := s.checkStorage(ex.owner, req.StorageID); err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(req.OutputDir, 0o755); err != nil {
		return nil, fmt.Errorf("mkdir output_dir: %w", err)
	}
	if err := os.MkdirAll(req.ArtifactsDir, 0o755); err != nil {
		return nil, fmt.Errorf("mkdir artifacts_dir: %w", err)
	}

	lockPath := filepath.Join(req.OutputDir, ".tarmac.lock")
	lockFile, err := acquireLockFile(lockPath)
	if err != nil {
		return nil, err
	}

	// Persist ownership before launching, including for failed starts.
	marker := filepath.Join(req.OutputDir, executionMarker)
	if err := os.Remove(marker); err != nil && !errors.Is(err, os.ErrNotExist) {
		releaseLockFile(lockFile)
		return nil, err
	}
	if err := os.WriteFile(marker, []byte(req.ExecutionID), 0600); err != nil {
		releaseLockFile(lockFile)
		return nil, err
	}
	logFile, err := os.OpenFile(ex.logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		releaseLockFile(lockFile)
		return nil, fmt.Errorf("open log file: %w", err)
	}

	// Retries share the output directory. Keep the JSONL history on disk but
	// only replay this attempt to the controller.
	if info, err := os.Stat(ex.metricsPath); err == nil {
		ex.metricsStart = info.Size()
	}
	cmd := buildSubprocessCmd(req.Command)
	if req.WorkDir != "" {
		cmd.Dir = req.WorkDir
	}
	configureProcessGroup(cmd)
	tmpDir, err := s.prepareTmpDir(ex.owner)
	if err != nil {
		_ = logFile.Close()
		releaseLockFile(lockFile)
		return nil, fmt.Errorf("prepare tmp dir: %w", err)
	}
	ex.tmpDir = tmpDir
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
	cmd.Env = buildEnv(req, s.listenAddr, ex.pythonDir, ex.tmpDir, ex.reportToken)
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
	ex.queued = false
	ex.startedAt = model.NowUnix()
	ex.mu.Unlock()

	return logFile, nil
}

// drainQueue scans s.queue in order and starts any queued execution whose resources are now available.
func (s *Server) drainQueue() {
	type startedPair struct {
		ex      *execution
		logFile *os.File
	}
	var started []startedPair

	s.mu.Lock()
	remaining := s.queue[:0]
	for _, ex := range s.queue {
		ex.mu.Lock()
		stillQueued := ex.queued && !ex.done
		ex.mu.Unlock()
		if !stillQueued {
			continue
		}
		if !s.canStartLocked(ex.req) {
			remaining = append(remaining, ex)
			continue
		}
		logFile, err := s.startExecutionLocked(ex)
		if err != nil {
			// Failed to start queued execution; record terminal error so controller reconciles it.
			now := model.NowUnix()
			ex.mu.Lock()
			ex.queued = false
			ex.done = true
			ex.finishedAt = now
			ex.exitInfo = &model.WorkerExitInfo{
				ExecutionID: ex.req.ExecutionID,
				ExitCode:    -1,
				Error:       err.Error(),
				FinishedAt:  now,
			}
			close(ex.doneCh)
			ex.mu.Unlock()
			continue
		}
		started = append(started, startedPair{ex: ex, logFile: logFile})
	}
	s.queue = remaining
	s.mu.Unlock()

	for _, pair := range started {
		go s.waitExecution(pair.ex, pair.logFile)
	}
}

// Only an explicit per-job request materializes the SDK. Each attempt gets
// its own import path so no other job sees a modified module or bytecode.
func preparePython() (string, error) {
	dir, err := os.MkdirTemp("", "tarmac-python-*")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, python.Filename), []byte(python.Module), 0600); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

func (ex *execution) cleanupPython() {
	if ex.pythonDir != "" {
		_ = os.RemoveAll(ex.pythonDir)
	}
}

func (s *Server) prepareTmpDir(owner string) (string, error) {
	base := s.cfg.DataDir
	if owner != "" {
		base = filepath.Join(base, "owners", owner)
	}
	root := filepath.Join(base, "tmp")
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	return os.MkdirTemp(root, "exec-*")
}

func (ex *execution) cleanupTmp() {
	if ex.tmpDir != "" {
		_ = os.RemoveAll(ex.tmpDir)
	}
}

func randomReportToken() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("crypto/rand failed: %v", err))
	}
	return hex.EncodeToString(b[:])
}

func buildEnv(req model.WorkerExecRequest, listenAddr, pythonDir, tmpDir, reportToken string) []string {
	envMap := make(map[string]string)
	for _, entry := range os.Environ() {
		if k, v, ok := strings.Cut(entry, "="); ok {
			envMap[k] = v
		}
	}

	// Default PYTHONUNBUFFERED=1 (user env can override).
	envMap["PYTHONUNBUFFERED"] = "1"
	for k, v := range req.Env {
		envMap[k] = v
	}

	if pythonDir != "" {
		path := envMap["PYTHONPATH"]
		if path != "" {
			path += string(os.PathListSeparator)
		}
		envMap["PYTHONPATH"] = path + pythonDir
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
	envMap["TARMAC_EXECUTION_ID"] = req.ExecutionID
	if req.Attempt > 0 {
		envMap["TARMAC_ATTEMPT"] = strconv.Itoa(req.Attempt)
	}
	if req.NodeID != "" {
		envMap["TARMAC_NODE_ID"] = req.NodeID
	}
	if req.Project != "" {
		envMap["TARMAC_PROJECT"] = req.Project
	}
	envMap["TARMAC_GPUS"] = strconv.Itoa(len(req.GPUs))
	envMap["TARMAC_OUTPUT_DIR"] = req.OutputDir
	envMap["TARMAC_ARTIFACTS_DIR"] = req.ArtifactsDir
	if len(req.DepOutputs) > 0 {
		if data, err := json.Marshal(req.DepOutputs); err == nil {
			envMap["TARMAC_DEPS"] = string(data)
		}
	}
	if tmpDir != "" {
		envMap["TARMAC_TMPDIR"] = tmpDir
	}
	envMap["TARMAC_REPORT_DIGITS"] = strconv.Itoa(req.ReportSignificantDigits)
	// Jobs run on this host. A wildcard bind address is not a portable HTTP destination.
	if host, port, err := net.SplitHostPort(listenAddr); err == nil {
		if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
			host = "::1"
			if ip.To4() != nil {
				host = "127.0.0.1"
			}
			listenAddr = net.JoinHostPort(host, port)
		}
	}
	reportURL := fmt.Sprintf("http://%s/report/%s", listenAddr, req.ExecutionID)
	if reportToken != "" {
		reportURL += "?token=" + reportToken
	}
	envMap["TARMAC_REPORT_URL"] = reportURL
	envMap["TARMAC_REPORT_BATCH"] = "1"

	out := make([]string, 0, len(envMap))
	for k, v := range envMap {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}

func (s *Server) waitExecution(ex *execution, logFile *os.File) {
	err := ex.cmd.Wait()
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
	cancelled := ex.cancelled
	oomSuspected := isOOMExit(cancelled, exitCode, sigName)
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
		releaseLockFile(ex.lockFile)
		ex.lockFile = nil
	}
	close(ex.doneCh)
	ex.mu.Unlock()

	s.drainQueue()
}

func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	execID := r.PathValue("exec_id")
	caller := callerOwner(r.Context())

	grace := s.cfg.CancelGracePeriod
	if params := r.URL.Query(); params.Has("grace_seconds") {
		seconds, err := strconv.Atoi(params.Get("grace_seconds"))
		if err != nil || seconds < 1 || seconds > 120 {
			writeJSONError(w, http.StatusBadRequest, "grace_seconds must be between 1 and 120")
			return
		}
		grace = time.Duration(seconds) * time.Second
	}

	s.mu.Lock()
	ex, ok := s.execs[execID]
	if !ok {
		s.mu.Unlock()
		writeJSONError(w, http.StatusNotFound, "execution not found")
		return
	}
	if !canAccess(caller, ex.owner) {
		s.mu.Unlock()
		writeJSONError(w, http.StatusForbidden, "forbidden")
		return
	}

	ex.mu.Lock()
	if ex.done {
		ex.mu.Unlock()
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"status": "already_completed"})
		return
	}
	if ex.queued {
		// Remove directly from worker queue and mark cancelled.
		for i, qex := range s.queue {
			if qex == ex {
				s.queue = append(s.queue[:i], s.queue[i+1:]...)
				break
			}
		}
		now := model.NowUnix()
		ex.queued = false
		ex.cancelled = true
		ex.done = true
		ex.finishedAt = now
		ex.exitInfo = &model.WorkerExitInfo{
			ExecutionID: ex.req.ExecutionID,
			ExitCode:    -1,
			Signal:      "CANCELLED",
			Cancelled:   true,
			FinishedAt:  now,
		}
		close(ex.doneCh)
		ex.mu.Unlock()
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"status": "cancelled", "execution_id": execID})
		return
	}
	ex.cancelled = true
	pgid := ex.pgid
	doneCh := ex.doneCh
	ex.mu.Unlock()
	s.mu.Unlock()

	terminateProcessTree(pgid)

	go func() {
		timer := time.NewTimer(grace)
		defer timer.Stop()
		select {
		case <-doneCh:
			return
		case <-timer.C:
			killProcessTree(pgid)
		}
	}()

	writeJSON(w, http.StatusAccepted, map[string]any{"status": "cancelling", "execution_id": execID})
}

func (s *Server) handleQueueReorder(w http.ResponseWriter, r *http.Request) {
	execID := r.PathValue("exec_id")
	caller := callerOwner(r.Context())

	var req model.WorkerReorderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid json: %v", err))
		return
	}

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

	idx := -1
	for i, qex := range s.queue {
		if qex == ex {
			idx = i
			break
		}
	}
	if idx < 0 {
		writeJSONError(w, http.StatusConflict, "execution is not queued")
		return
	}

	target, err := req.Target(idx, len(s.queue))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	if target != idx {
		s.queue = append(s.queue[:idx], s.queue[idx+1:]...)
		s.queue = append(s.queue[:target], append([]*execution{ex}, s.queue[target:]...)...)
	}

	writeJSON(w, http.StatusOK, model.WorkerReorderResponse{
		ExecutionID:   execID,
		QueuePosition: target,
	})
}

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
			if (cleanRel == "" || cleanRel == ".") && (entry.Name() == executionMarker || entry.Name() == ".tarmac.lock") {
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

// Keep counters intact and preserve the scale of small measurements such as
// learning rates. Finite, fractional float64s are well below the overflow limit.
func reportNumber(v float64, digits int) float64 {
	if math.Trunc(v) == v {
		return v
	}
	rounded, _ := strconv.ParseFloat(strconv.FormatFloat(v, 'g', digits, 64), 64)
	return rounded
}

func validateAndNormalizeReport(report *model.WorkerReportRequest, digits int) error {
	if report.Config != nil && (len(report.Config) == 0 || report.Config[0] != '{') {
		return errors.New("config must be a JSON object")
	}
	if report.StageProgress != nil {
		if err := report.StageProgress.Normalize(); err != nil {
			return err
		}
	}
	report.Conclusion = strings.TrimSpace(report.Conclusion)
	report.Phase = model.MetricPhase(report.Phase)
	if report.Step != nil && len(report.Metrics) == 0 {
		return errors.New("step requires metrics")
	}
	if report.Config == nil && report.Conclusion == "" && strings.TrimSpace(report.Message) == "" &&
		report.StageProgress == nil && len(report.Metrics) == 0 {
		return errors.New("empty report")
	}
	// Normalize once before the report enters the worker log and is replayed
	// to the controller. Configuration and free text are application data.
	if digits > 0 {
		for key, value := range report.Metrics {
			report.Metrics[key] = reportNumber(value, digits)
		}
		if report.Step != nil {
			*report.Step = reportNumber(*report.Step, digits)
		}
	}
	return nil
}

func (s *Server) handleReport(w http.ResponseWriter, r *http.Request) {
	execID := r.PathValue("exec_id")
	ex, ok := s.getExec(execID)
	if !ok {
		writeJSONError(w, http.StatusNotFound, "execution not found")
		return
	}
	if ex.reportToken != "" {
		tok := r.URL.Query().Get("token")
		if tok == "" {
			if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
				tok = strings.TrimPrefix(auth, "Bearer ")
			}
		}
		if subtle.ConstantTimeCompare([]byte(tok), []byte(ex.reportToken)) != 1 {
			writeJSONError(w, http.StatusUnauthorized, "invalid report token")
			return
		}
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxReportBodyBytes)
	rawBody, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "report payload too large")
			return
		}
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("read body: %v", err))
		return
	}
	trimmed := bytes.TrimSpace(rawBody)
	if len(trimmed) == 0 {
		writeJSONError(w, http.StatusBadRequest, "empty report")
		return
	}

	var reports []model.WorkerReportRequest
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	if trimmed[0] == '[' {
		if err := decoder.Decode(&reports); err != nil {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid json: %v", err))
			return
		}
		if decoder.Decode(new(json.RawMessage)) != io.EOF {
			writeJSONError(w, http.StatusBadRequest, "expected a single JSON payload")
			return
		}
		if len(reports) == 0 {
			writeJSONError(w, http.StatusBadRequest, "empty report")
			return
		}
		if len(reports) > maxReportBatchSize {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("report batch exceeds limit of %d", maxReportBatchSize))
			return
		}
	} else {
		var single model.WorkerReportRequest
		if err := decoder.Decode(&single); err != nil {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid json: %v", err))
			return
		}
		if decoder.Decode(new(json.RawMessage)) != io.EOF {
			writeJSONError(w, http.StatusBadRequest, "expected a single JSON report")
			return
		}
		reports = []model.WorkerReportRequest{single}
	}

	now := model.NowUnix()
	var buf bytes.Buffer
	for i := range reports {
		if err := validateAndNormalizeReport(&reports[i], ex.req.ReportSignificantDigits); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		record := model.WorkerMetricEntry{
			Config:        reports[i].Config,
			Conclusion:    reports[i].Conclusion,
			Timestamp:     now,
			Phase:         reports[i].Phase,
			Step:          reports[i].Step,
			StageProgress: reports[i].StageProgress,
			Message:       reports[i].Message,
			Metrics:       reports[i].Metrics,
		}
		line, err := json.Marshal(record)
		if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}

	ex.mu.Lock()
	f, err := os.OpenFile(ex.metricsPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err == nil {
		_, err = f.Write(buf.Bytes())
		if err == nil {
			ex.activity.ReportAt = now
		}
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
	if !canAccess(callerOwner(r.Context()), ex.owner) {
		writeJSONError(w, http.StatusForbidden, "forbidden")
		return
	}
	var afterOffset int64
	if raw := r.URL.Query().Get("after_offset"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed < 0 {
			writeJSONError(w, http.StatusBadRequest, "after_offset must be a non-negative integer")
			return
		}
		afterOffset = parsed
	}

	ex.mu.Lock()
	// A cancelled queue entry never established a start offset. Its shared
	// output directory may still hold reports from previous attempts.
	if ex.startedAt == 0 {
		ex.mu.Unlock()
		w.Header().Set("Tarmac-Metrics-Offset", "0")
		writeJSON(w, http.StatusOK, []json.RawMessage{})
		return
	}
	metricsPath := ex.metricsPath
	start := ex.metricsStart
	ex.mu.Unlock()

	f, err := os.Open(metricsPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			w.Header().Set("Tarmac-Metrics-Offset", "0")
			writeJSON(w, http.StatusOK, []json.RawMessage{})
			return
		}
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	available := info.Size() - start
	if available < 0 {
		available = 0
	}
	if afterOffset >= available {
		w.Header().Set("Tarmac-Metrics-Offset", strconv.FormatInt(available, 10))
		writeJSON(w, http.StatusOK, []json.RawMessage{})
		return
	}
	if _, err := f.Seek(start+afterOffset, io.SeekStart); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	raw, err := io.ReadAll(f)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Reports can exceed the default 64 KiB token limit of bufio.Scanner.
	items := make([]json.RawMessage, 0)
	decoder := json.NewDecoder(bytes.NewReader(raw))
	var consumed int64
	for {
		var item json.RawMessage
		if err := decoder.Decode(&item); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			writeJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		items = append(items, item)
		consumed = decoder.InputOffset()
	}
	for consumed < int64(len(raw)) && (raw[consumed] == '\n' || raw[consumed] == '\r' || raw[consumed] == ' ' || raw[consumed] == '\t') {
		consumed++
	}
	w.Header().Set("Tarmac-Metrics-Offset", strconv.FormatInt(afterOffset+consumed, 10))
	writeJSON(w, http.StatusOK, items)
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

func (s *Server) getExec(execID string) (*execution, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ex, ok := s.execs[execID]
	return ex, ok
}

func (ex *execution) summaryLocked() model.WorkerExecSummary {
	status := "running"
	if ex.queued && !ex.done {
		status = "queued"
	}
	s := model.WorkerExecSummary{
		ExecutionID: ex.req.ExecutionID,
		JobID:       ex.req.JobID,
		BatchID:     ex.req.BatchID,
		JobName:     ex.req.JobName,
		Owner:       ex.owner,
		GPUs:        ex.req.GPUs,
		Status:      status,
		StartedAt:   ex.startedAt,
		OutputDir:   ex.req.OutputDir,
	}
	if status == "running" && !ex.done {
		snapshot := ex.activity
		s.Activity = &snapshot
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

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
