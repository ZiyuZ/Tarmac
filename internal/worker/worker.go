package worker

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/gpu"
	"github.com/ZiyuZ/Tarmac/internal/model"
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
	vramTrip      *model.VRAMTrip
	vramSince     map[string]time.Time
	vramSample    time.Time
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
	s.loadAckedOutputs()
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
	go s.gpuCache.run(probeCtx, 2*time.Second, timeout, s.probeGPUs)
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
		s.VRAMTrip = ex.exitInfo.VRAMTrip
		s.OOMSuspect = ex.exitInfo.OOMSuspected
		s.WriteRestricted = ex.exitInfo.WriteRestricted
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
