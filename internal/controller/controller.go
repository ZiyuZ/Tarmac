package controller

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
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
	restarts        map[string]*pendingRestart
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
		restarts:        make(map[string]*pendingRestart),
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
