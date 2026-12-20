package controller

import (
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/artifacts"
	"github.com/ZiyuZ/Tarmac/internal/gpu"
	"github.com/ZiyuZ/Tarmac/internal/logpage"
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
	Version            string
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
	mux        http.Handler

	settingsWriteMu sync.Mutex
	purgeMu         sync.Mutex
	storage         storageCache
	resourceLocks   [64]sync.RWMutex
	dispatchLocks   [64]sync.Mutex
	batchLocks      [64]sync.Mutex
	queueMu         sync.Mutex
	queueRevision   uint64
	connections     sync.Map // node ID -> *nodeConnection
	connecting      sync.WaitGroup
	mu              sync.RWMutex
	listenAddr      string
	queueReasons    map[string][]model.QueueReason
	nodeStatuses    map[string]*model.WorkerStatusResponse
	metricCursors   map[string]metricCursor // execution_id -> reports and active stage
	lastUsageAt     map[string]int64        // node_id -> unix timestamp of last node_usage sample
	lastNodeEventAt map[string]int64        // node_id -> unix timestamp of last node_updated SSE event
	lastNodeState   map[string]string       // node_id -> state key for throttling idle SSE events
	settings        model.Settings
}

// New creates a new Controller.
func New(cfg Config, st *store.Store, tm *transport.Manager, sy *syncer.Syncer, ne *notify.Engine) *Controller {
	if cfg.Version == "" {
		cfg.Version = "dev"
	}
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
		tm = transport.NewManager(transport.ManagerConfig{Version: cfg.Version})
	}
	if sy == nil {
		sy = syncer.New("")
	}
	if ne == nil {
		ne = notify.NewEngine(st, nil)
	}

	c := &Controller{
		cfg:             cfg,
		store:           st,
		transport:       tm,
		syncer:          sy,
		notify:          ne,
		events:          NewEventHub(),
		listenAddr:      cfg.ListenAddr,
		nodeStatuses:    make(map[string]*model.WorkerStatusResponse),
		metricCursors:   make(map[string]metricCursor),
		lastUsageAt:     make(map[string]int64),
		lastNodeEventAt: make(map[string]int64),
		lastNodeState:   make(map[string]string),
		settings:        loadSettings(st),
	}
	c.storage.attachStore(st)
	c.notify.SetTTLMinutes(c.settings.NotifyTTLMinutes)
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

	ctx, cancelConnections := context.WithCancel(ctx)
	defer func() {
		cancelConnections()
		c.connecting.Wait()
		c.transport.DetachAll()
	}()
	stopNotifications := c.notify.StartRetries(ctx)
	defer stopNotifications()
	stopRetention := c.startRetentionLoop(ctx)
	defer stopRetention()
	stopPurge := c.startPurgeLoop(ctx)
	defer stopPurge()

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
			return ctx.Err()
		case err := <-errCh:
			c.notify.Close()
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
		nc := c.connection(node.ID)
		if !nc.TryLock() {
			continue
		}
		client, ok := c.transport.Client(node.ID)
		if !ok && node.AutoConnect {
			c.restoreNode(ctx, node.ID, nc)
			continue
		}
		if !ok {
			nc.Unlock()
			continue
		}
		nc.Unlock()
		status, err := client.Status(ctx)
		// Stop or edit can race an in-flight poll. Ignore stale replies.
		if !nc.TryLock() {
			continue
		}
		if current, ok := c.transport.Client(node.ID); !ok || current != client {
			nc.Unlock()
			continue
		}
		if err != nil {
			if ctx.Err() != nil {
				nc.Unlock()
				return
			}
			if node.AutoConnect {
				// A surviving client does not imply its worker survived. Drop only
				// the transport and reconnect through the normal health handshake.
				c.transport.StopNode(node.ID, false)
				nc.retryLater()
				c.clearNodeStatus(node.ID)
			}
			node.Status = model.NodeStatusOffline
			node.LastError = err.Error()
			_ = c.store.UpdateNodeTelemetry(ctx, node)
			c.publishNode(node)
			nc.Unlock()
			continue
		}

		// An empty poll after all acknowledgements is the safe point to
		// reconnect and replace a compatible worker with the new build.
		if c.transport.Draining(node.ID) && len(status.Running)+len(status.Queued)+len(status.Completed) == 0 {
			c.transport.StopNode(node.ID, false)
			c.clearNodeStatus(node.ID)
			c.restoreNode(ctx, node.ID, nc)
			continue
		}
		nc.reset()
		now := model.NowUnix()
		node.Status = model.NodeStatusOnline
		node.LastError = ""
		node.LastSeenAt = now
		node.GPUProbeError = gpuProbeProblem(status)
		offset := workerOffset(now - status.WorkerTime)
		node.GPUSnapshot = status.GPUs
		node.CPUPercent = status.CPUPercent
		node.MemUsedMB = status.MemUsedMB
		node.MemTotalMB = status.MemTotalMB
		node.DiskFreeGB = status.DiskFreeGB
		node.DiskTotalGB = status.DiskTotalGB
		node.OSInfo = status.OSInfo
		node.Hostname = status.Hostname
		_ = c.store.UpdateNodeTelemetry(ctx, node)

		stateKey := fmt.Sprintf("%s|%d|%d|%s", node.Status, len(status.Running), len(status.Completed), node.GPUProbeError)

		c.mu.Lock()
		reconnected := c.nodeStatuses[node.ID] == nil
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
			c.publishNode(node)
		}
		nc.Unlock()

		activeExecs := make(map[string]struct{}, len(status.Running)+len(status.Queued)+len(status.Completed))
		for _, exec := range status.Running {
			activeExecs[exec.ExecutionID] = struct{}{}
			c.reconcileRunningExec(ctx, client, exec, offset)
		}
		for _, exec := range status.Queued {
			activeExecs[exec.ExecutionID] = struct{}{}
		}
		completionCtx := ctx
		if reconnected {
			completionCtx = notify.FromReconnectedWorker(ctx)
		}
		for _, exec := range status.Completed {
			activeExecs[exec.ExecutionID] = struct{}{}
			c.reconcileCompletedExec(completionCtx, client, exec, offset)
		}
		c.reconcileOrphanedJobs(completionCtx, node.ID, activeExecs)
	}
}

// Only a successful status response can tell us an execution has disappeared.
func (c *Controller) reconcileOrphanedJobs(ctx context.Context, nodeID string, activeExecs map[string]struct{}) {
	for _, st := range []model.JobStatus{model.JobStatusQueued, model.JobStatusSyncing, model.JobStatusRunning, model.JobStatusCollecting} {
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
			c.mu.Lock()
			delete(c.metricCursors, job.ExecutionID)
			c.mu.Unlock()
			job.Status = model.JobStatusFailed
			save := c.store.UpdateJob
			if st == model.JobStatusCollecting {
				// Preserve the recorded exit code and time. Missing results alone
				// must never trigger a second training run.
				job.FailureReason = "worker lost execution before final metrics were collected. Command not retried."
			} else {
				job.FailureReason = "worker lost execution (restarted or crashed)"
				job.FinishedAt = model.NowUnix()
				if st == model.JobStatusQueued || st == model.JobStatusSyncing {
					// Keep the lost reservation in history without charging a run.
					job.RetryBase++
					save = c.store.RequeueFailedJob
				} else {
					save = c.saveExecutionOutcome
				}
			}
			if err := save(ctx, job); err != nil {
				continue
			}
			c.events.Publish("job_updated", job)
			if job.Status == model.JobStatusFailed {
				c.handleJobTerminal(ctx, job)
			}
		}
	}
}

func (c *Controller) reconcileRunningExec(ctx context.Context, client transport.WorkerClient, exec model.WorkerExecSummary, offset workerOffset) {
	job, err := c.store.GetJob(ctx, exec.JobID)
	if err != nil || job.ExecutionID != exec.ExecutionID {
		return
	}
	if job.Status == model.JobStatusQueued {
		job.Status = model.JobStatusRunning
		if exec.StartedAt > 0 {
			job.StartedAt = offset.at(exec.StartedAt)
		}
		_ = c.store.UpdateJob(ctx, job)
		c.events.Publish("job_updated", job)
	}

	_ = c.mergeReports(ctx, client, job, offset)
}

type incrementalMetricsClient interface {
	MetricsFrom(ctx context.Context, execID string, afterOffset int64) (entries []model.WorkerMetricEntry, nextOffset int64, incremental bool, err error)
}

func (c *Controller) mergeReports(ctx context.Context, client transport.WorkerClient, job *model.Job, offset workerOffset) error {
	execID := job.ExecutionID

	c.mu.Lock()
	cursor := c.metricCursors[execID]
	c.mu.Unlock()

	var (
		entries     []model.WorkerMetricEntry
		nextOffset  int64
		incremental bool
		err         error
	)
	if ic, ok := client.(incrementalMetricsClient); ok {
		afterOffset := int64(0)
		if cursor.incremental {
			afterOffset = cursor.offset
		}
		entries, nextOffset, incremental, err = ic.MetricsFrom(ctx, execID, afterOffset)
	} else {
		entries, err = client.Metrics(ctx, execID)
	}
	if err != nil {
		return err
	}

	var newEntries []model.WorkerMetricEntry
	if incremental {
		newEntries = entries
	} else {
		if len(entries) <= cursor.count {
			return nil
		}
		newEntries = entries[cursor.count:]
	}
	if len(newEntries) == 0 {
		if incremental && (!cursor.incremental || nextOffset != cursor.offset) {
			c.mu.Lock()
			cursor.incremental = true
			cursor.offset = nextOffset
			c.metricCursors[execID] = cursor
			c.mu.Unlock()
		}
		return nil
	}

	// Replay the ordered execution log on restart. Commit the cursor only after persistence.
	prog := &model.JobProgress{}
	if cursor.count > 0 && job.Progress != nil {
		*prog = *job.Progress
	}
	for i, entry := range newEntries {
		entry.Timestamp = offset.at(entry.Timestamp)
		cursor.mergeProgress(prog, entry)
		if len(entry.Metrics) > 0 || entry.Message != "" || entry.Config != nil || entry.Conclusion != "" {
			if err := c.store.InsertJobMetric(ctx, &model.JobMetric{
				ExecutionID: execID,
				ReportIndex: cursor.count + i + 1,
				Config:      entry.Config,
				Conclusion:  entry.Conclusion,
				JobID:       job.ID,
				Phase:       entry.Phase,
				Step:        entry.Step,
				Message:     entry.Message,
				Metrics:     entry.Metrics,
				CreatedAt:   entry.Timestamp,
			}); err != nil {
				// Leave the cursor unchanged. A replay skips already stored rows.
				return err
			}
		}
	}
	if job.Status != model.JobStatusRunning {
		prog.StageETASeconds = 0
	}
	job.Progress = prog
	if err := c.store.UpdateJob(ctx, job); err != nil {
		return err
	}

	c.mu.Lock()
	cursor.count += len(newEntries)
	if incremental {
		cursor.incremental = true
		cursor.offset = nextOffset
	}
	c.metricCursors[execID] = cursor
	c.mu.Unlock()

	c.events.Publish("job_progress", map[string]any{
		"job_id":       job.ID,
		"batch_id":     job.BatchID,
		"execution_id": execID,
		"progress":     job.Progress,
	})
	return nil
}

func (c *Controller) reconcileCompletedExec(ctx context.Context, client transport.WorkerClient, exec model.WorkerExecSummary, offset workerOffset) {
	job, err := c.store.GetJob(ctx, exec.JobID)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			_ = client.Ack(ctx, exec.ExecutionID)
		}
		return
	}
	if job.ExecutionID != exec.ExecutionID || job.Status.IsTerminal() {
		// A previous attempt, or an ACK lost after the terminal update.
		_ = client.Ack(ctx, exec.ExecutionID)
		return
	}

	// The process has exited, even if collecting its results takes several polls.
	job.ExitCode = exec.ExitCode
	job.StartedAt = offset.at(exec.StartedAt)
	job.FinishedAt = offset.at(exec.FinishedAt)
	if job.Status != model.JobStatusCollecting {
		job.Status = model.JobStatusCollecting
		job.FailureReason = ""
		if err := c.store.UpdateJob(ctx, job); err != nil {
			return
		}
		c.events.Publish("job_updated", job)
	}

	// The worker retains unacknowledged executions. Retry on the next poll
	// after a failed fetch or write, without retrying the command itself.
	if err := c.mergeReports(ctx, client, job, offset); err != nil {
		return
	}

	job.Artifacts = c.collectArtifacts(ctx, client, job, exec.ExecutionID)
	c.collectFinalLog(ctx, client, job, exec.ExecutionID)

	if exec.Cancelled {
		job.Status = model.JobStatusCancelled
	} else if exec.ExitCode != nil && *exec.ExitCode == 0 {
		job.Status = model.JobStatusSucceeded
		job.FailureReason = ""
	} else {
		job.Status = model.JobStatusFailed
		job.FailureReason = "execution failed"
		if exec.OOMSuspect {
			job.FailureReason = "exit 137 (suspected OOM/SIGKILL)"
		} else if exec.ExitCode != nil {
			job.FailureReason = fmt.Sprintf("exit %d", *exec.ExitCode)
		}
	}

	if err := c.saveExecutionOutcome(ctx, job); err != nil {
		return
	}
	c.events.Publish("job_updated", job)

	_ = client.Ack(ctx, exec.ExecutionID)
	c.mu.Lock()
	delete(c.metricCursors, exec.ExecutionID)
	c.mu.Unlock()

	if job.Status.IsTerminal() {
		c.handleJobTerminal(ctx, job)
	}
}

// Persist the attempt and its next state together. Only an exhausted failure
// becomes visible to dependencies, batch policies and notification delivery.
func (c *Controller) saveExecutionOutcome(ctx context.Context, job *model.Job) error {
	if job.Status == model.JobStatusFailed && job.Attempt-job.RetryBase <= job.MaxRetries {
		return c.store.RequeueFailedJob(ctx, job)
	}
	return c.store.UpdateJob(ctx, job)
}

func (c *Controller) collectArtifacts(ctx context.Context, client transport.WorkerClient, job *model.Job, execID string) []model.ArtifactInfo {
	var collected []model.ArtifactInfo
	var totalBytes int64
	destBase := filepath.Join(c.cfg.DataDir, "artifacts", job.BatchID, job.ID)
	limitBytes := c.cfg.ArtifactLimitBytes
	if s := c.getSettings(); s.ArtifactMaxMB > 0 {
		limitBytes = int64(s.ArtifactMaxMB) * 1024 * 1024
	}

	list := func(dir string) (*model.WorkerFilesListResponse, error) {
		return client.FilesList(ctx, execID, dir)
	}
	collect := func(rel string, entry model.WorkerFileEntry) error {
		if entry.SizeBytes < 0 || entry.SizeBytes > limitBytes-totalBytes {
			return nil
		}
		f, err := artifacts.Create(destBase, rel)
		if err != nil {
			return nil
		}
		defer f.Close()
		n, err := client.DownloadFile(ctx, execID, entry.Path, f)
		if err == nil {
			totalBytes += n
			collected = append(collected, model.ArtifactInfo{Path: rel, SizeBytes: n})
		}
		return ctx.Err()
	}

	// Artifact collection is best effort. Share the byte budget across directories.
	if files, err := list("artifacts"); err == nil {
		_ = artifacts.Walk(files.Entries, list, collect)
	}
	if job.CollectGlob != "" {
		globs := strings.Split(job.CollectGlob, ",")
		if files, err := list(""); err == nil {
			_ = artifacts.Walk(files.Entries, nil, func(rel string, entry model.WorkerFileEntry) error {
				if matchesAnyGlob(entry.Name, globs) {
					return collect(rel, entry)
				}
				return nil
			})
		}
	}

	return collected
}

func (c *Controller) logPath(jobID string) string {
	return filepath.Join(c.cfg.DataDir, "logs", jobID+".log")
}

// Both automatic and manual retries pass through claimJob. Move the old
// archive before assigning the next execution ID, even if sync later fails.
// A fresh directory lets Rename preserve old archives without overwriting.
func (c *Controller) archiveAttemptLog(job *model.Job) error {
	if job.Attempt == 0 {
		return nil
	}
	path := c.logPath(job.ID)
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	dir, err := os.MkdirTemp(filepath.Dir(path), fmt.Sprintf("%s.attempt-%d-", job.ID, job.Attempt))
	if err != nil {
		return err
	}
	if err := os.Rename(path, filepath.Join(dir, filepath.Base(path))); err != nil {
		_ = os.Remove(dir)
		return err
	}
	return nil
}

func (c *Controller) collectFinalLog(ctx context.Context, client transport.WorkerClient, job *model.Job, execID string) {
	logPath := c.logPath(job.ID)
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
		resp, err := client.Logs(ctx, execID, logpage.Query{Offset: offset}, 65536)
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
		if job.Status == model.JobStatusCancelled && !job.SilentCancel {
			// The final worker poll may have started before the cancel request.
			if current, err := c.store.GetJob(ctx, job.ID); err == nil && current.Attempt == job.Attempt {
				job.SilentCancel = current.SilentCancel
			}
		}
		if dependents, err := c.store.ListJobDependents(ctx, job.ID); err == nil {
			for _, id := range dependents {
				c.blockDependent(ctx, job.ID, id)
			}
		}
	}

	if job.Status == model.JobStatusFailed {
		if batch, err := c.store.GetBatch(ctx, job.BatchID); err == nil && batch.OnFailure == model.OnFailureStopBatch {
			c.stopBatchQueuedJobs(ctx, batch.ID)
		}
	}

	c.notify.OnJobTerminal(ctx, job)
	c.archiveEphemeral(ctx, []string{job.BatchID})
}

// Both a scheduler tick and a terminal callback can observe the same failure.
// Only the caller that transitions the queued job propagates it and notifies.
func (c *Controller) blockDependent(ctx context.Context, upstreamID, id string) {
	if job := c.markDependentBlocked(ctx, upstreamID, id); job != nil {
		c.handleJobTerminal(ctx, job)
	}
}

// Recheck both sides under the queue lock in case of a retry or stale snapshot.
func (c *Controller) markDependentBlocked(ctx context.Context, upstreamID, id string) *model.Job {
	c.queueMu.Lock()
	defer c.queueMu.Unlock()
	job, err := c.store.GetJob(ctx, id)
	if err != nil || job.Status != model.JobStatusQueued || job.ExecutionID != "" || !slices.Contains(job.DependsOn, upstreamID) {
		return nil
	}
	upstream, err := c.store.GetJob(ctx, upstreamID)
	if err != nil || !upstream.Status.IsTerminal() || upstream.Status == model.JobStatusSucceeded {
		return nil
	}
	job.SilentCancel = upstream.CancelAcknowledged() && upstream.BatchID == job.BatchID
	job.Status = model.JobStatusBlocked
	job.FailureReason = "upstream job failed/cancelled"
	job.FinishedAt = model.NowUnix()
	if err := c.store.UpdateJob(ctx, job); err != nil {
		return nil
	}
	c.events.Publish("job_updated", job)
	return job
}

func (c *Controller) stopBatchQueuedJobs(ctx context.Context, batchID string) {
	c.queueMu.Lock()
	defer c.queueMu.Unlock()
	jobs, err := c.store.ListJobs(ctx, store.JobFilter{BatchID: batchID, Status: model.JobStatusQueued})
	if err != nil {
		return
	}
	now := model.NowUnix()
	for _, j := range jobs {
		j.Status = model.JobStatusCancelled
		j.FailureReason = "batch stopped on failure"
		j.FinishedAt = now
		if err := c.store.UpdateJob(ctx, j); err != nil {
			continue
		}
		c.events.Publish("job_updated", j)
	}
}

func (c *Controller) publishNode(node *model.Node) {
	snapshot := *node
	snapshot.GPUSnapshot = append([]model.GPUInfo(nil), node.GPUSnapshot...)
	c.decorateNode(&snapshot)
	c.events.Publish("node_updated", &snapshot)
}

// Probe metadata is transient, like the live worker status.
func (c *Controller) decorateNode(node *model.Node) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	node.ExecutionActivity = nil
	node.GPUSampledAt = 0
	st := c.nodeStatuses[node.ID]
	if node.Status == model.NodeStatusOnline {
		node.GPUProbeError = gpuProbeProblem(st)
	}
	if st != nil && node.Status == model.NodeStatusOnline {
		offset := workerOffset(node.LastSeenAt - st.WorkerTime)
		node.GPUSampledAt = offset.at(st.GPUSampledAt)
		for _, exec := range st.Running {
			if exec.Activity != nil {
				if node.ExecutionActivity == nil {
					node.ExecutionActivity = make(map[string]model.ExecutionActivity)
				}
				node.ExecutionActivity[exec.ExecutionID] = offset.activity(*exec.Activity)
			}
		}
	}
	applyGPUThreshold(node, c.settings)
}

// Persist raw telemetry. Derive eligibility when rendering or scheduling so
// settings changes take effect without waiting for another GPU sample.
func applyGPUThreshold(node *model.Node, settings model.Settings) {
	for i := range node.GPUSnapshot {
		gpu.ApplyVRAMLimit(&node.GPUSnapshot[i], settings.ExternalGPUBusyPercent)
	}
}

// Keep a reference snapshot valid through worker admission and serialize edits
// with checks against the same node’s managed names.
func (c *Controller) resourceLock(id string) *sync.RWMutex {
	return &c.resourceLocks[crc32.ChecksumIEEE([]byte(id))%uint32(len(c.resourceLocks))]
}

// Bound lock storage while allowing cancellation of unrelated jobs during a
// worker request. Never hold a dispatch lock during workspace synchronization.
func (c *Controller) dispatchLock(id string) *sync.Mutex {
	return &c.dispatchLocks[crc32.ChecksumIEEE([]byte(id))%uint32(len(c.dispatchLocks))]
}

// Serialize a pause with the final handoff to the worker, without blocking
// queue changes while project files are syncing or a job is running.
func (c *Controller) batchDispatchLock(id string) *sync.Mutex {
	return &c.batchLocks[crc32.ChecksumIEEE([]byte(id))%uint32(len(c.batchLocks))]
}

func (c *Controller) claimJob(ctx context.Context, candidate *model.Job, plan *placement) (*model.Job, error) {
	lock := c.dispatchLock(candidate.ID)
	lock.Lock()
	defer lock.Unlock()
	job, err := c.reserveJob(ctx, candidate, plan)
	if err != nil {
		return nil, err
	}
	if job.Status == model.JobStatusFailed {
		c.handleJobTerminal(ctx, job)
		return nil, errors.New(job.FailureReason)
	}
	return job, nil
}

// A move or an edit invalidates the entire scheduling pass, even if this
// job kept its old priority. Release before syncing or handling a failure.
func (c *Controller) reserveJob(ctx context.Context, candidate *model.Job, plan *placement) (*model.Job, error) {
	node := plan.node
	c.queueMu.Lock()
	defer c.queueMu.Unlock()
	if plan.queueRevision != c.queueRevision {
		return nil, errQueueChanged
	}
	job, err := c.store.GetJob(ctx, candidate.ID)
	if err != nil {
		return nil, err
	}
	if job.Status != model.JobStatusQueued || job.ExecutionID != "" || job.BatchPaused ||
		job.Attempt != candidate.Attempt || job.ConfigRevision != candidate.ConfigRevision {
		return nil, errors.New("job is no longer awaiting dispatch")
	}
	if err := c.archiveAttemptLog(job); err != nil {
		return nil, fmt.Errorf("archive previous execution log: %w", err)
	}
	job.Status = model.JobStatusSyncing
	job.FailureReason = ""
	job.AssignedNode = node.ID
	job.AssignedGPUs = plan.gpus
	job.SyncSummary = &model.SyncSummary{SourceDir: job.WorkDir, TargetDir: plan.targetDir}
	job.Attempt++
	job.ExecutionID = fmt.Sprintf("%s-%d-%d", job.ID, job.Attempt, time.Now().UnixNano())
	job.StorageID = plan.storageID
	job.OutputDir = filepath.Join(node.DataDir, "jobs", job.BatchID, job.Name)
	job.StartedAt = model.NowUnix()
	if job.NeedsWorkspaceReset() && node.Kind == model.NodeKindLocal && job.WorkDir != "" {
		job.Status = model.JobStatusFailed
		job.FailureReason = "clean_workspace cannot be used when local node shares the source work_dir"
		job.FinishedAt = model.NowUnix()
	}
	if err := c.store.UpdateJob(ctx, job); err != nil {
		return nil, err
	}
	c.events.Publish("job_updated", job)
	return job, nil
}

// resolveDepOutputs returns a map of upstream dependency job name (or job ID on
// cross-batch name collisions) to its output directory when it ran on the same node.
func (c *Controller) resolveDepOutputs(ctx context.Context, job *model.Job, nodeID string) map[string]string {
	if len(job.DependsOn) == 0 {
		return nil
	}
	var sameNode []*model.Job
	nameCounts := make(map[string]int, len(job.DependsOn))
	for _, depID := range job.DependsOn {
		dep, err := c.store.GetJob(ctx, depID)
		if err != nil || dep.Status != model.JobStatusSucceeded || dep.AssignedNode != nodeID || dep.OutputDir == "" {
			continue
		}
		sameNode = append(sameNode, dep)
		nameCounts[dep.Name]++
	}
	if len(sameNode) == 0 {
		return nil
	}
	out := make(map[string]string, len(sameNode))
	for _, dep := range sameNode {
		key := dep.Name
		if key == "" || nameCounts[key] > 1 {
			key = dep.ID
		}
		out[key] = dep.OutputDir
	}
	return out
}

func (c *Controller) dispatchJob(ctx context.Context, candidate *model.Job, plan *placement) error {
	node, gpus := plan.node, plan.gpus
	client, ok := c.transport.Client(node.ID)
	if !ok || c.transport.Draining(node.ID) {
		return fmt.Errorf("worker unavailable for dispatch on node %s", node.ID)
	}
	if plan.storageID == "" {
		return errors.New("worker storage identity is unavailable")
	}
	job, err := c.claimJob(ctx, candidate, plan)
	if err != nil {
		return err
	}
	execID, outputDir := job.ExecutionID, job.OutputDir
	syncRes, err := c.syncer.SyncWithReset(ctx, client, node, job.WorkDir, plan.targetDir, job.NeedsWorkspaceReset())
	var status *model.WorkerStatusResponse
	if err == nil && job.GPUs > 0 {
		// Status reads the worker cache, never a synchronous nvidia-smi call.
		status, _ = client.Status(ctx)
	}
	lock := c.dispatchLock(job.ID)
	lock.Lock()
	defer lock.Unlock()
	batchLock := c.batchDispatchLock(job.BatchID)
	batchLock.Lock()
	defer batchLock.Unlock()
	// A cancellation, retry or batch pause may have arrived during sync.
	current, readErr := c.store.GetJob(ctx, job.ID)
	if readErr != nil {
		return readErr
	}
	if current.Status != model.JobStatusSyncing || current.ExecutionID != execID {
		return errors.New("job is no longer awaiting execution")
	}
	job = current
	if err != nil {
		job.Status = model.JobStatusFailed
		job.FailureReason = fmt.Sprintf("sync failed: %v", err)
		job.FinishedAt = model.NowUnix()
		if saveErr := c.saveExecutionOutcome(ctx, job); saveErr != nil {
			return errors.Join(err, saveErr)
		}
		c.events.Publish("job_updated", job)
		if job.Status.IsTerminal() {
			c.handleJobTerminal(ctx, job)
		}
		return err
	}
	job.WorkspaceCleaned = job.CleanWorkspace
	job.GitCommit = syncRes.Git.Commit
	job.GitDirty = syncRes.Git.Dirty
	job.SyncSummary = &model.SyncSummary{
		TargetDir: syncRes.TargetDir,
		Uploaded:  syncRes.Uploaded,
		Deleted:   syncRes.Deleted,
		Mode:      syncRes.Mode,
		SourceDir: job.WorkDir,
	}
	if job.BatchPaused || (job.GPUs > 0 && !placementStillValid(job, gpus, status, c.getSettings())) {
		// No process started. Release the reservation without spending a retry.
		job.ResetForQueue()
		job.Attempt--
		if err := c.store.UpdateJob(ctx, job); err != nil {
			return err
		}
		c.events.Publish("job_updated", job)
		if job.BatchPaused {
			return errQueueChanged
		}
		return errors.New("GPU placement changed during sync")
	}
	if err := c.store.UpdateJob(ctx, job); err != nil {
		return err
	}

	mergedEnv := make(map[string]string)
	for k, v := range node.Env {
		mergedEnv[k] = v
	}
	for k, v := range job.Env {
		mergedEnv[k] = v
	}

	depOutputs := c.resolveDepOutputs(ctx, job, node.ID)

	request := model.WorkerExecRequest{
		ReportSignificantDigits: c.getSettings().ReportSignificantDigits,

		ResourceRoot: node.ResourceRoot,
		Project:      plan.project,
		StorageID:    job.StorageID,
		ExecutionID:  execID,
		JobID:        job.ID,
		BatchID:      job.BatchID,
		JobName:      job.Name,
		NodeID:       node.ID,
		Attempt:      job.Attempt,
		InjectPython: job.InjectPython,
		Command:      job.Command,
		WorkDir:      syncRes.TargetDir,
		Env:          mergedEnv,
		GPUs:         gpus,
		OutputDir:    outputDir,
		ArtifactsDir: filepath.Join(outputDir, "artifacts"),
		DepOutputs:   depOutputs,
	}
	// Snapshot the selected node's references after sync, without persisting
	// machine-specific paths in the submitted job or carrying them into retries.
	var execResp *model.WorkerExecResponse
	resources := c.resourceLock(node.ID)
	resources.RLock()
	request.References, err = c.store.VisibleReferences(ctx, node.ID, plan.project)
	if err == nil {
		execResp, err = client.Exec(ctx, request)
	}
	resources.RUnlock()
	if err != nil {
		job.Status = model.JobStatusFailed
		job.FailureReason = fmt.Sprintf("worker exec failed: %v", err)
		job.FinishedAt = model.NowUnix()
		if saveErr := c.store.UpdateJob(ctx, job); saveErr != nil {
			return errors.Join(err, saveErr)
		}
		c.events.Publish("job_updated", job)
		c.handleJobTerminal(ctx, job)
		return err
	}

	if execResp != nil && execResp.Status == "queued" {
		job.Status = model.JobStatusQueued
		job.StartedAt = 0
	} else {
		job.Status = model.JobStatusRunning
		job.StartedAt = model.NowUnix()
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
