package controller

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/notify"
	"github.com/ZiyuZ/Tarmac/internal/store"
	"github.com/ZiyuZ/Tarmac/internal/syncer"
	"github.com/ZiyuZ/Tarmac/internal/transport"
)

const (
	defaultListenAddr         = "127.0.0.1:7700"
	defaultPollInterval       = 500 * time.Millisecond
	defaultArtifactLimitBytes = 100 * 1024 * 1024 // 100 MiB
)

// Config configures the Tarmac Controller.
type Config struct {
	ListenAddr         string
	DataDir            string
	PollInterval       time.Duration
	ArtifactLimitBytes int64
	StaticHandler      http.Handler
}

// Controller is the central control plane: scheduler, reconciler, REST+SSE server.
type Controller struct {
	cfg       Config
	store     *store.Store
	transport *transport.Manager
	syncer    *syncer.Syncer
	notify    *notify.Engine
	events    *EventHub

	httpServer *http.Server
	mux        *http.ServeMux

	mu              sync.RWMutex
	listenAddr      string
	nodeStatuses    map[string]*model.WorkerStatusResponse
	metricCursors   map[string]int    // execution_id -> number of metrics already persisted
	lastUsageAt     map[string]int64  // node_id -> unix timestamp of last node_usage sample
	lastNodeEventAt map[string]int64  // node_id -> unix timestamp of last node_updated SSE event
	lastNodeState   map[string]string // node_id -> state key for throttling idle SSE events
	settings        model.Settings
}

// New creates a new Controller.
func New(cfg Config, st *store.Store, tm *transport.Manager, sy *syncer.Syncer, ne *notify.Engine) *Controller {
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = defaultListenAddr
	}
	if cfg.DataDir == "" {
		cfg.DataDir = os.TempDir()
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = defaultPollInterval
	}
	if cfg.ArtifactLimitBytes <= 0 {
		cfg.ArtifactLimitBytes = defaultArtifactLimitBytes
	}
	if tm == nil {
		tm = transport.NewManager(transport.ManagerConfig{})
	}
	if sy == nil {
		sy = syncer.New("")
	}
	if ne == nil {
		ne = notify.NewEngine(st, nil)
	}

	c := &Controller{
		cfg:           cfg,
		store:         st,
		transport:     tm,
		syncer:        sy,
		notify:        ne,
		events:        NewEventHub(),
		listenAddr:    cfg.ListenAddr,
		nodeStatuses:    make(map[string]*model.WorkerStatusResponse),
		metricCursors:   make(map[string]int),
		lastUsageAt:     make(map[string]int64),
		lastNodeEventAt: make(map[string]int64),
		lastNodeState:   make(map[string]string),
		settings:        loadSettings(st),
	}
	c.mux = c.routes()
	c.httpServer = &http.Server{
		Handler:           c.mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	return c
}

// Handler returns the HTTP handler for the Controller REST + SSE API.
func (c *Controller) Handler() http.Handler {
	return c.mux
}

// ListenAddr returns the bound HTTP listen address.
func (c *Controller) ListenAddr() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.listenAddr
}

// Start starts the HTTP server and the background scheduler/reconciliation loop.
func (c *Controller) Start(ctx context.Context) error {
	ln, err := net.Listen("tcp", c.cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", c.cfg.ListenAddr, err)
	}
	c.mu.Lock()
	c.listenAddr = ln.Addr().String()
	c.mu.Unlock()

	errCh := make(chan error, 1)
	go func() {
		if err := c.httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	ticker := time.NewTicker(c.cfg.PollInterval)
	defer ticker.Stop()

	// Run an initial tick immediately.
	c.Tick(ctx)

	for {
		select {
		case <-ctx.Done():
			shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = c.httpServer.Shutdown(shutCtx)
			c.notify.Close()
			c.transport.DetachAll()
			return ctx.Err()
		case err := <-errCh:
			c.notify.Close()
			c.transport.DetachAll()
			return err
		case <-ticker.C:
			c.Tick(ctx)
		}
	}
}

// Tick executes one reconciliation + scheduling cycle.
func (c *Controller) Tick(ctx context.Context) {
	c.reconcileNodes(ctx)
	c.scheduleQueuedJobs(ctx)
}

func (c *Controller) reconcileNodes(ctx context.Context) {
	nodes, err := c.store.ListNodes(ctx)
	if err != nil {
		return
	}

	for _, node := range nodes {
		if !node.Enabled {
			continue
		}
		client, ok := c.transport.Client(node.ID)
		if !ok {
			if node.Status == model.NodeStatusOnline {
				node.Status = model.NodeStatusOffline
				_ = c.store.UpdateNodeTelemetry(ctx, node)
				c.events.Publish("node_updated", node)
			}
			continue
		}

		status, err := client.Status(ctx)
		if err != nil {
			node.Status = model.NodeStatusOffline
			node.LastError = err.Error()
			_ = c.store.UpdateNodeTelemetry(ctx, node)
			c.events.Publish("node_updated", node)
			continue
		}

		now := model.NowUnix()
		node.Status = model.NodeStatusOnline
		node.LastError = ""
		node.LastSeenAt = now
		node.GPUSnapshot = status.GPUs
		node.CPUPercent = status.CPUPercent
		node.MemUsedMB = status.MemUsedMB
		node.MemTotalMB = status.MemTotalMB
		node.DiskFreeGB = status.DiskFreeGB
		node.DiskTotalGB = status.DiskTotalGB
		node.OSInfo = status.OSInfo
		node.Hostname = status.Hostname
		_ = c.store.UpdateNodeTelemetry(ctx, node)

		stateKey := fmt.Sprintf("%s|%d|%d", node.Status, len(status.Running), len(status.Completed))

		c.mu.Lock()
		c.nodeStatuses[node.ID] = status
		sampleInterval := int64(c.settings.UsageSampleIntervalSec)
		if sampleInterval <= 0 {
			sampleInterval = 30
		}
		lastSample := c.lastUsageAt[node.ID]
		shouldSample := lastSample == 0 || now-lastSample >= sampleInterval
		if shouldSample {
			c.lastUsageAt[node.ID] = now
		}

		prevState := c.lastNodeState[node.ID]
		lastEv := c.lastNodeEventAt[node.ID]
		shouldPublish := prevState != stateKey || now-lastEv >= 5
		if shouldPublish {
			c.lastNodeState[node.ID] = stateKey
			c.lastNodeEventAt[node.ID] = now
		}
		c.mu.Unlock()

		if shouldSample {
			var utilSum float64
			var vramUsed, vramTotal int
			for _, g := range status.GPUs {
				utilSum += float64(g.Utilization)
				vramUsed += g.MemoryUsedMB
				vramTotal += g.MemoryTotalMB
			}
			var utilAvg float64
			if len(status.GPUs) > 0 {
				utilAvg = utilSum / float64(len(status.GPUs))
			}
			_ = c.store.AppendNodeUsage(ctx, &model.NodeUsage{
				NodeID:      node.ID,
				CPUPercent:  status.CPUPercent,
				MemUsedMB:   status.MemUsedMB,
				MemTotalMB:  status.MemTotalMB,
				GPUUtilAvg:  utilAvg,
				VRAMUsedMB:  vramUsed,
				VRAMTotalMB: vramTotal,
				CreatedAt:   now,
			})
		}

		if shouldPublish {
			c.events.Publish("node_updated", node)
		}

		activeExecs := make(map[string]struct{}, len(status.Running)+len(status.Queued)+len(status.Completed))
		for _, exec := range status.Running {
			activeExecs[exec.ExecutionID] = struct{}{}
			c.reconcileRunningExec(ctx, client, exec)
		}
		for _, exec := range status.Queued {
			activeExecs[exec.ExecutionID] = struct{}{}
		}
		for _, exec := range status.Completed {
			activeExecs[exec.ExecutionID] = struct{}{}
			c.reconcileCompletedExec(ctx, client, exec)
		}
		c.reconcileOrphanedJobs(ctx, node.ID, activeExecs)
	}
}

// reconcileOrphanedJobs detects jobs that were dispatched to nodeID (queued on the worker or running)
// but disappeared from the worker's reported state (e.g. after a worker restart).
func (c *Controller) reconcileOrphanedJobs(ctx context.Context, nodeID string, activeExecs map[string]struct{}) {
	for _, st := range []model.JobStatus{model.JobStatusQueued, model.JobStatusSyncing, model.JobStatusRunning} {
		jobs, err := c.store.ListJobs(ctx, store.JobFilter{Status: st})
		if err != nil {
			continue
		}
		for _, job := range jobs {
			if job.AssignedNode != nodeID || job.ExecutionID == "" {
				continue
			}
			if _, ok := activeExecs[job.ExecutionID]; ok {
				continue
			}
			if st == model.JobStatusQueued || st == model.JobStatusSyncing || job.Attempt <= job.MaxRetries {
				job.Status = model.JobStatusQueued
				job.ExecutionID = ""
				job.AssignedNode = ""
				job.AssignedGPUs = nil
				job.StartedAt = 0
				_ = c.store.UpdateJob(ctx, job)
				c.events.Publish("job_updated", job)
			} else {
				job.Status = model.JobStatusFailed
				job.FailureReason = "worker lost execution (restarted or crashed)"
				job.FinishedAt = model.NowUnix()
				_ = c.store.UpdateJob(ctx, job)
				c.events.Publish("job_updated", job)
				c.handleJobTerminal(ctx, job)
			}
		}
	}
}

func (c *Controller) reconcileRunningExec(ctx context.Context, client transport.WorkerClient, exec model.WorkerExecSummary) {
	job, err := c.store.GetJob(ctx, exec.JobID)
	if err != nil || job.ExecutionID != exec.ExecutionID {
		return
	}
	if job.Status == model.JobStatusQueued {
		job.Status = model.JobStatusRunning
		if exec.StartedAt > 0 {
			job.StartedAt = exec.StartedAt
		}
		_ = c.store.UpdateJob(ctx, job)
		c.events.Publish("job_updated", job)
	}

	entries, err := client.Metrics(ctx, exec.ExecutionID)
	if err != nil || len(entries) == 0 {
		return
	}

	c.mu.Lock()
	prevCount := c.metricCursors[exec.ExecutionID]
	c.mu.Unlock()

	if len(entries) <= prevCount {
		return
	}

	prog := &model.JobProgress{}
	if job.Progress != nil {
		*prog = *job.Progress
	}
	for _, entry := range entries[prevCount:] {
		if len(entry.Metrics) > 0 {
			_ = c.store.InsertJobMetric(ctx, &model.JobMetric{
				JobID:     job.ID,
				Phase:     entry.Phase,
				Step:      entry.Step,
				Percent:   entry.Percent,
				Message:   entry.Message,
				Metrics:   entry.Metrics,
				CreatedAt: entry.Timestamp,
			})
		}
		if entry.Step != nil {
			prog.Step = entry.Step
		}
		if entry.Percent != nil {
			prog.Percent = entry.Percent
		}
		if entry.Message != "" {
			prog.Message = entry.Message
		}
		if len(entry.Metrics) > 0 {
			prog.Metrics = entry.Metrics
		}
		if entry.Timestamp > 0 {
			prog.UpdatedAt = entry.Timestamp
		}
	}
	job.Progress = prog
	_ = c.store.UpdateJob(ctx, job)

	c.mu.Lock()
	c.metricCursors[exec.ExecutionID] = len(entries)
	c.mu.Unlock()

	c.events.Publish("job_progress", map[string]any{
		"job_id":   job.ID,
		"batch_id": job.BatchID,
		"progress": job.Progress,
	})
}

func (c *Controller) reconcileCompletedExec(ctx context.Context, client transport.WorkerClient, exec model.WorkerExecSummary) {
	job, err := c.store.GetJob(ctx, exec.JobID)
	if err != nil {
		_ = client.Ack(ctx, exec.ExecutionID)
		return
	}
	if job.ExecutionID != exec.ExecutionID {
		// Stale execution from a previous attempt; ack and ignore.
		_ = client.Ack(ctx, exec.ExecutionID)
		return
	}

	// Flush any final metrics reported before exit.
	c.reconcileRunningExec(ctx, client, exec)

	// Collect lightweight artifacts before acknowledging.
	job.Status = model.JobStatusCollecting
	_ = c.store.UpdateJob(ctx, job)
	c.events.Publish("job_updated", job)

	artifacts := c.collectArtifacts(ctx, client, job, exec.ExecutionID)
	job.Artifacts = artifacts
	c.collectFinalLog(ctx, client, job, exec.ExecutionID)

	if exec.ExitCode != nil {
		code := *exec.ExitCode
		job.ExitCode = &code
	}

	terminal := false
	if exec.Cancelled {
		job.Status = model.JobStatusCancelled
		job.FinishedAt = exec.FinishedAt
		terminal = true
	} else if exec.ExitCode != nil && *exec.ExitCode == 0 {
		job.Status = model.JobStatusSucceeded
		job.FailureReason = ""
		job.FinishedAt = exec.FinishedAt
		terminal = true
	} else {
		reason := "execution failed"
		if exec.OOMSuspect {
			reason = "exit 137 (suspected OOM/SIGKILL)"
		} else if exec.ExitCode != nil {
			reason = fmt.Sprintf("exit %d", *exec.ExitCode)
		}
		if job.Attempt <= job.MaxRetries {
			// Requeue for automatic retry without firing terminal failure notification.
			job.Status = model.JobStatusQueued
			job.FailureReason = reason
			job.AssignedNode = ""
			job.AssignedGPUs = nil
			job.ExecutionID = ""
		} else {
			job.Status = model.JobStatusFailed
			job.FailureReason = reason
			job.FinishedAt = exec.FinishedAt
			terminal = true
		}
	}

	_ = c.store.UpdateJob(ctx, job)
	c.events.Publish("job_updated", job)

	_ = client.Ack(ctx, exec.ExecutionID)
	c.mu.Lock()
	delete(c.metricCursors, exec.ExecutionID)
	c.mu.Unlock()

	if terminal {
		c.handleJobTerminal(ctx, job)
	}
}

func (c *Controller) collectArtifacts(ctx context.Context, client transport.WorkerClient, job *model.Job, execID string) []model.ArtifactInfo {
	var collected []model.ArtifactInfo
	var totalBytes int64
	destBase := filepath.Join(c.cfg.DataDir, "artifacts", job.BatchID, job.ID)
	limitBytes := c.cfg.ArtifactLimitBytes
	if s := c.getSettings(); s.ArtifactMaxMB > 0 {
		limitBytes = int64(s.ArtifactMaxMB) * 1024 * 1024
	}

	// 1. Collect everything from TARMAC_ARTIFACTS_DIR (relative "artifacts" under output_dir).
	if list, err := client.FilesList(ctx, execID, "artifacts"); err == nil && len(list.Entries) > 0 {
		for _, entry := range list.Entries {
			if entry.IsDir {
				continue
			}
			if totalBytes+entry.SizeBytes > limitBytes {
				break
			}
			n, err := c.downloadArtifact(ctx, client, execID, entry.Path, filepath.Join(destBase, entry.Name))
			if err == nil {
				totalBytes += n
				collected = append(collected, model.ArtifactInfo{Path: entry.Name, SizeBytes: n})
			}
		}
	}

	// 2. Fallback collect_glob from output_dir root.
	if job.CollectGlob != "" {
		globs := strings.Split(job.CollectGlob, ",")
		if list, err := client.FilesList(ctx, execID, ""); err == nil {
			for _, entry := range list.Entries {
				if entry.IsDir {
					continue
				}
				if !matchesAnyGlob(entry.Name, globs) {
					continue
				}
				if totalBytes+entry.SizeBytes > limitBytes {
					break
				}
				n, err := c.downloadArtifact(ctx, client, execID, entry.Path, filepath.Join(destBase, entry.Name))
				if err == nil {
					totalBytes += n
					collected = append(collected, model.ArtifactInfo{Path: entry.Name, SizeBytes: n})
				}
			}
		}
	}

	return collected
}

func (c *Controller) collectFinalLog(ctx context.Context, client transport.WorkerClient, job *model.Job, execID string) {
	logPath := filepath.Join(c.cfg.DataDir, "logs", job.ID+".log")
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return
	}
	f, err := os.Create(logPath)
	if err != nil {
		return
	}
	defer f.Close()

	var offset int64
	for {
		resp, err := client.Logs(ctx, execID, offset, 65536)
		if err != nil || resp == nil {
			return
		}
		if resp.Data != "" {
			_, _ = f.WriteString(resp.Data)
		}
		if resp.EOF || resp.NextOffset <= offset {
			return
		}
		offset = resp.NextOffset
	}
}

func (c *Controller) downloadArtifact(ctx context.Context, client transport.WorkerClient, execID, relPath, dstPath string) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return 0, err
	}
	f, err := os.Create(dstPath)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	return client.DownloadFile(ctx, execID, relPath, f)
}

func matchesAnyGlob(name string, globs []string) bool {
	for _, g := range globs {
		g = strings.TrimSpace(g)
		if g == "" {
			continue
		}
		if ok, _ := filepath.Match(g, name); ok {
			return true
		}
	}
	return false
}

func (c *Controller) handleJobTerminal(ctx context.Context, job *model.Job) {
	if job.Status == model.JobStatusFailed || job.Status == model.JobStatusCancelled || job.Status == model.JobStatusBlocked {
		c.blockDownstream(ctx, job.ID)
	}

	if job.Status == model.JobStatusFailed {
		if batch, err := c.store.GetBatch(ctx, job.BatchID); err == nil && batch.OnFailure == model.OnFailureStopBatch {
			c.stopBatchQueuedJobs(ctx, batch.ID)
		}
	}

	c.notify.OnJobTerminal(ctx, job)
}

func (c *Controller) blockDownstream(ctx context.Context, upstreamID string) {
	dependents, err := c.store.ListJobDependents(ctx, upstreamID)
	if err != nil {
		return
	}
	now := model.NowUnix()
	for _, depID := range dependents {
		depJob, err := c.store.GetJob(ctx, depID)
		if err != nil || depJob.Status.IsTerminal() {
			continue
		}
		depJob.Status = model.JobStatusBlocked
		depJob.FailureReason = "upstream job failed/cancelled"
		depJob.FinishedAt = now
		_ = c.store.UpdateJob(ctx, depJob)
		c.events.Publish("job_updated", depJob)
		c.blockDownstream(ctx, depJob.ID)
		c.notify.OnJobTerminal(ctx, depJob)
	}
}

func (c *Controller) stopBatchQueuedJobs(ctx context.Context, batchID string) {
	jobs, err := c.store.ListJobs(ctx, store.JobFilter{BatchID: batchID, Status: model.JobStatusQueued})
	if err != nil {
		return
	}
	now := model.NowUnix()
	for _, j := range jobs {
		j.Status = model.JobStatusCancelled
		j.FailureReason = "batch stopped on failure"
		j.FinishedAt = now
		_ = c.store.UpdateJob(ctx, j)
		c.events.Publish("job_updated", j)
	}
}

func (c *Controller) scheduleQueuedJobs(ctx context.Context) {
	queued, err := c.store.ListJobs(ctx, store.JobFilter{Status: model.JobStatusQueued})
	if err != nil || len(queued) == 0 {
		return
	}

	nodes, err := c.store.ListNodes(ctx)
	if err != nil {
		return
	}
	allJobs, err := c.store.ListJobs(ctx, store.JobFilter{})
	if err != nil {
		return
	}

	jobByID := make(map[string]*model.Job, len(allJobs))
	// Track active (node, workDir) pairs and reserved GPUs in this scheduling pass.
	activeProjects := make(map[string]bool)
	reservedGPUs := make(map[string]map[string]bool)
	for _, j := range allJobs {
		jobByID[j.ID] = j
		if j.Status == model.JobStatusSyncing || j.Status == model.JobStatusRunning || (j.Status == model.JobStatusQueued && j.ExecutionID != "") {
			if j.AssignedNode != "" && j.WorkDir != "" {
				activeProjects[j.AssignedNode+"|"+j.WorkDir] = true
			}
			if j.AssignedNode != "" {
				if reservedGPUs[j.AssignedNode] == nil {
					reservedGPUs[j.AssignedNode] = make(map[string]bool)
				}
				for _, g := range j.AssignedGPUs {
					reservedGPUs[j.AssignedNode][g] = true
				}
			}
		}
	}

	// Sort candidate nodes: IsDefault DESC, Priority DESC, ID ASC.
	sort.SliceStable(nodes, func(i, j int) bool {
		if nodes[i].IsDefault != nodes[j].IsDefault {
			return nodes[i].IsDefault
		}
		if nodes[i].Priority != nodes[j].Priority {
			return nodes[i].Priority > nodes[j].Priority
		}
		return nodes[i].ID < nodes[j].ID
	})

	for _, job := range queued {
		if job.ExecutionID != "" {
			// Already dispatched and queued inside the target Worker.
			continue
		}
		ready, blocked := c.checkDepsReady(job, jobByID)
		if blocked {
			job.Status = model.JobStatusBlocked
			job.FailureReason = "upstream dependency failed"
			job.FinishedAt = model.NowUnix()
			_ = c.store.UpdateJob(ctx, job)
			c.events.Publish("job_updated", job)
			c.notify.OnJobTerminal(ctx, job)
			continue
		}
		if !ready {
			continue
		}

		node, gpus, ok := c.matchNode(job, nodes, activeProjects, reservedGPUs)
		if !ok {
			continue
		}

		if err := c.dispatchJob(ctx, job, node, gpus); err == nil {
			if job.WorkDir != "" {
				activeProjects[node.ID+"|"+job.WorkDir] = true
			}
			if reservedGPUs[node.ID] == nil {
				reservedGPUs[node.ID] = make(map[string]bool)
			}
			for _, g := range gpus {
				reservedGPUs[node.ID][g] = true
			}
		}
	}
}

func (c *Controller) checkDepsReady(job *model.Job, jobByID map[string]*model.Job) (ready bool, blocked bool) {
	for _, depID := range job.DependsOn {
		dep, ok := jobByID[depID]
		if !ok {
			return false, true
		}
		switch dep.Status {
		case model.JobStatusSucceeded:
			continue
		case model.JobStatusFailed, model.JobStatusCancelled, model.JobStatusBlocked:
			return false, true
		default:
			return false, false
		}
	}
	return true, false
}

func (c *Controller) matchNode(
	job *model.Job,
	nodes []*model.Node,
	activeProjects map[string]bool,
	reservedGPUs map[string]map[string]bool,
) (*model.Node, []string, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	for _, node := range nodes {
		if !node.Enabled || node.Paused || node.Status != model.NodeStatusOnline {
			continue
		}
		if job.NodeReq != "" && job.NodeReq != "auto" && node.ID != job.NodeReq {
			continue
		}
		if !hasAllTags(node.Tags, job.RequireTags) {
			continue
		}
		if _, ok := c.transport.Client(node.ID); !ok {
			continue
		}
		if job.WorkDir != "" && activeProjects[node.ID+"|"+job.WorkDir] {
			continue
		}

		st := c.nodeStatuses[node.ID]
		diskFree := node.DiskFreeGB
		if st != nil && st.DiskFreeGB > 0 {
			diskFree = st.DiskFreeGB
		}
		if job.MinDiskGB > 0 && diskFree > 0 && diskFree < float64(job.MinDiskGB) {
			continue
		}

		if job.GPUs == 0 {
			return node, nil, true
		}

		var available []string
		for _, g := range node.GPUSnapshot {
			if g.ExternalBusy || g.AssignedJobID != "" {
				continue
			}
			if reservedGPUs[node.ID] != nil && reservedGPUs[node.ID][g.UUID] {
				continue
			}
			if job.MinVRAMMB > 0 && g.MemoryFreeMB < job.MinVRAMMB {
				continue
			}
			id := g.UUID
			if id == "" {
				id = fmt.Sprintf("%d", g.Index)
			}
			available = append(available, id)
			if len(available) == job.GPUs {
				return node, available, true
			}
		}
	}
	return nil, nil, false
}

func (c *Controller) dispatchJob(ctx context.Context, job *model.Job, node *model.Node, gpus []string) error {
	client, ok := c.transport.Client(node.ID)
	if !ok {
		return fmt.Errorf("no worker client for node %s", node.ID)
	}

	execID := fmt.Sprintf("%s-%d-%d", job.ID, job.Attempt+1, time.Now().UnixNano())
	targetWorkDir := job.WorkDir
	if node.Kind != model.NodeKindLocal && job.WorkDir != "" {
		targetWorkDir = filepath.Join(node.WorkRoot, syncer.ResolveProjectName(job.WorkDir))
	}
	outputDir := filepath.Join(node.DataDir, "jobs", job.BatchID, job.Name)
	job.Status = model.JobStatusSyncing
	job.AssignedNode = node.ID
	job.AssignedGPUs = gpus
	job.ExecutionID = execID
	job.Attempt++
	job.OutputDir = outputDir
	job.StartedAt = model.NowUnix()
	_ = c.store.UpdateJob(ctx, job)
	c.events.Publish("job_updated", job)
	if job.CleanWorkspace && node.Kind == model.NodeKindLocal && job.WorkDir != "" && filepath.Clean(targetWorkDir) == filepath.Clean(job.WorkDir) {
		job.Status = model.JobStatusFailed
		job.FailureReason = "clean_workspace cannot be used when local node shares the source work_dir"
		job.FinishedAt = model.NowUnix()
		_ = c.store.UpdateJob(ctx, job)
		c.events.Publish("job_updated", job)
		c.handleJobTerminal(ctx, job)
		return fmt.Errorf("%s", job.FailureReason)
	}

	syncRes, err := c.syncer.SyncWithReset(ctx, client, node, job.WorkDir, targetWorkDir, job.CleanWorkspace)
	if err != nil {
		job.Status = model.JobStatusFailed
		job.FailureReason = fmt.Sprintf("sync failed: %v", err)
		job.FinishedAt = model.NowUnix()
		_ = c.store.UpdateJob(ctx, job)
		c.events.Publish("job_updated", job)
		c.handleJobTerminal(ctx, job)
		return err
	}
	job.CleanWorkspace = false
	job.GitCommit = syncRes.Git.Commit
	job.GitDirty = syncRes.Git.Dirty
	job.GitDiff = syncRes.Git.Diff
	job.SyncSummary = &model.SyncSummary{
		Uploaded:     syncRes.Uploaded,
		Deleted:      syncRes.Deleted,
		SkippedLocal: syncRes.SkippedLocal,
	}
	_ = c.store.UpdateJob(ctx, job)

	mergedEnv := make(map[string]string)
	for k, v := range node.Env {
		mergedEnv[k] = v
	}
	for k, v := range job.Env {
		mergedEnv[k] = v
	}

	execResp, err := client.Exec(ctx, model.WorkerExecRequest{
		ExecutionID:  execID,
		JobID:        job.ID,
		BatchID:      job.BatchID,
		JobName:      job.Name,
		Command:      job.Command,
		WorkDir:      syncRes.TargetDir,
		Env:          mergedEnv,
		GPUs:         gpus,
		OutputDir:    outputDir,
		ArtifactsDir: filepath.Join(outputDir, "artifacts"),
	})
	if err != nil {
		job.Status = model.JobStatusFailed
		job.FailureReason = fmt.Sprintf("worker exec failed: %v", err)
		job.FinishedAt = model.NowUnix()
		_ = c.store.UpdateJob(ctx, job)
		c.events.Publish("job_updated", job)
		c.handleJobTerminal(ctx, job)
		return err
	}

	if execResp != nil && execResp.Status == "queued" {
		job.Status = model.JobStatusQueued
	} else {
		job.Status = model.JobStatusRunning
	}
	_ = c.store.UpdateJob(ctx, job)
	c.events.Publish("job_updated", job)
	return nil
}

// controllerClientID returns a stable identifier for this Controller used when enrolling with Direct Workers.
func (c *Controller) controllerClientID(ctx context.Context) string {
	kv, err := c.store.GetSettings(ctx)
	if err == nil {
		if id := strings.TrimSpace(kv["controller_id"]); id != "" {
			return id
		}
	}
	host, _ := os.Hostname()
	if host == "" {
		host = "controller"
	}
	id := fmt.Sprintf("%s-%s", host, randomHex(4))
	_ = c.store.SetSettings(ctx, map[string]string{"controller_id": id})
	return id
}

func hasAllTags(have, req []string) bool {
	if len(req) == 0 {
		return true
	}
	set := make(map[string]bool, len(have))
	for _, t := range have {
		set[t] = true
	}
	for _, r := range req {
		if !set[r] {
			return false
		}
	}
	return true
}

func defaultSettings() model.Settings {
	return model.Settings{
		UsageSampleIntervalSec:   30,
		UsageRetentionHours:      72,
		DefaultMaxRetries:        1,
		DefaultOnFailure:         string(model.OnFailureContinue),
		DefaultNotifyOn:          string(model.NotifySmart),
		DefaultNotifyDebounceSec: 30,
		CancelGraceSeconds:       5,
		ExternalGPUBusyMB:        1024,
		ArtifactMaxMB:            100,
	}
}

func loadSettings(st *store.Store) model.Settings {
	cfg := defaultSettings()
	if st == nil {
		return cfg
	}
	kv, err := st.GetSettings(context.Background())
	if err != nil {
		return cfg
	}
	if raw, ok := kv["usage_sample_interval_sec"]; ok {
		if v, err := strconv.Atoi(raw); err == nil && v >= 5 && v <= 300 {
			cfg.UsageSampleIntervalSec = v
		}
	}
	if raw, ok := kv["usage_retention_hours"]; ok {
		if v, err := strconv.Atoi(raw); err == nil && v >= 1 && v <= 720 {
			cfg.UsageRetentionHours = v
		}
	}
	if raw, ok := kv["default_max_retries"]; ok {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 && v <= 10 {
			cfg.DefaultMaxRetries = v
		}
	}
	if raw, ok := kv["default_on_failure"]; ok && isValidOnFailure(raw) {
		cfg.DefaultOnFailure = raw
	}
	if raw, ok := kv["default_notify_on"]; ok && isValidNotifyOn(raw) {
		cfg.DefaultNotifyOn = raw
	}
	if raw, ok := kv["default_notify_debounce_sec"]; ok {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 && v <= 600 {
			cfg.DefaultNotifyDebounceSec = v
		}
	}
	if raw, ok := kv["cancel_grace_seconds"]; ok {
		if v, err := strconv.Atoi(raw); err == nil && v >= 1 && v <= 120 {
			cfg.CancelGraceSeconds = v
		}
	}
	if raw, ok := kv["external_gpu_busy_mb"]; ok {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 && v <= 65536 {
			cfg.ExternalGPUBusyMB = v
		}
	}
	if raw, ok := kv["artifact_max_mb"]; ok {
		if v, err := strconv.Atoi(raw); err == nil && v >= 1 && v <= 2048 {
			cfg.ArtifactMaxMB = v
		}
	}
	return cfg
}

func isValidOnFailure(v string) bool {
	return v == string(model.OnFailureContinue) || v == string(model.OnFailureStopBatch)
}

func isValidNotifyOn(v string) bool {
	switch model.NotifyPolicy(v) {
	case model.NotifySmart, model.NotifyBatchOnly, model.NotifyEveryJob, model.NotifyFailureOnly, model.NotifyNone:
		return true
	default:
		return false
	}
}

func (c *Controller) getSettings() model.Settings {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.settings
}
