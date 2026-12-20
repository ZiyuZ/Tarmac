package controller

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/gpu"
	"github.com/ZiyuZ/Tarmac/internal/logpage"
	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
	"github.com/ZiyuZ/Tarmac/internal/transport"
)

func (c *Controller) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/version", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"version": c.cfg.Version})
	})

	mux.HandleFunc("GET /api/status", c.handleStatus)
	mux.HandleFunc("GET /api/storage", c.handleStorageSnapshots)
	mux.HandleFunc("POST /api/storage", c.handleStorageScan)

	// Nodes
	mux.HandleFunc("GET /api/ssh/hosts", c.handleListSSHHosts)
	mux.HandleFunc("GET /api/nodes", c.handleListNodes)
	mux.HandleFunc("POST /api/nodes", c.handleCreateNode)
	mux.HandleFunc("POST /api/nodes/test", c.handleTestNode)
	mux.HandleFunc("PUT /api/nodes/{id}", c.handleUpdateNode)
	mux.HandleFunc("DELETE /api/nodes/{id}", c.handleDeleteNode)
	mux.HandleFunc("POST /api/nodes/{id}/start", c.handleStartNode)
	mux.HandleFunc("POST /api/nodes/{id}/stop", c.handleStopNode)
	mux.HandleFunc("POST /api/nodes/{id}/pause", c.handlePauseNode(true))
	mux.HandleFunc("POST /api/nodes/{id}/resume", c.handlePauseNode(false))
	mux.HandleFunc("POST /api/nodes/{id}/default", c.handleSetDefaultNode)
	mux.HandleFunc("GET /api/nodes/{id}/usage", c.handleNodeUsage)
	mux.HandleFunc("GET /api/nodes/{id}/resources/resolve", c.handleResolveResources)
	mux.HandleFunc("POST /api/nodes/{id}/resources/external/delete-preview", c.handleExternalResources)
	for _, method := range []string{"GET", "PUT", "DELETE"} {
		mux.HandleFunc(method+" /api/nodes/{id}/resources", c.handleResources)
		mux.HandleFunc(method+" /api/nodes/{id}/resources/external", c.handleExternalResources)
	}

	// Batches
	mux.HandleFunc("GET /api/batches", c.handleListBatches)
	mux.HandleFunc("GET /api/batches/{id}", c.handleGetBatch)
	mux.HandleFunc("PATCH /api/batches/{id}", c.handleEditBatch)
	mux.HandleFunc("GET /api/batches/{id}/metrics-summary", c.handleBatchMetricsSummary)
	mux.HandleFunc("POST /api/batches/archive-completed", c.handleArchiveCompletedBatches)
	mux.HandleFunc("POST /api/batches/purge", c.handlePurge)
	mux.HandleFunc("POST /api/batches/{id}/reorder", c.handleReorderBatch)
	mux.HandleFunc("POST /api/batches/{id}/pause", c.handlePauseBatch(true))
	mux.HandleFunc("POST /api/batches/{id}/resume", c.handlePauseBatch(false))
	mux.HandleFunc("POST /api/batches/{id}/cancel", c.handleCancelBatch)
	mux.HandleFunc("POST /api/batches/{id}/archive", c.handleArchiveBatch)
	mux.HandleFunc("POST /api/batches/{id}/unarchive", c.handleUnarchiveBatch)
	mux.HandleFunc("POST /api/batches/submit", c.handleSubmitBatch)

	mux.HandleFunc("GET /api/results/{id}", c.handleResult)
	mux.HandleFunc("GET /api/compare", c.handleCompare)
	mux.HandleFunc("GET /api/jobs/{id}/diagnose", c.handleDiagnose)
	mux.HandleFunc("POST /api/jobs/{id}/promote-resource", c.handlePromoteResource)

	// Jobs
	mux.HandleFunc("POST /api/jobs", c.handleCreateJob)
	mux.HandleFunc("GET /api/jobs", c.handleListJobs)
	mux.HandleFunc("GET /api/jobs/{id}", c.handleGetJob)
	mux.HandleFunc("PATCH /api/jobs/{id}", c.handleEditJob)
	mux.HandleFunc("GET /api/jobs/{id}/revisions", c.handleJobRevisions)
	mux.HandleFunc("POST /api/jobs/{id}/cancel", c.handleCancelJob)
	mux.HandleFunc("POST /api/jobs/{id}/retry", c.handleRetryJob)
	mux.HandleFunc("POST /api/jobs/{id}/priority", c.handlePriorityJob)
	mux.HandleFunc("POST /api/jobs/{id}/reorder", c.handleReorderJob)
	mux.HandleFunc("GET /api/jobs/{id}/attempts", c.handleJobAttempts)
	mux.HandleFunc("GET /api/jobs/{id}/logs", c.handleJobLogs)
	mux.HandleFunc("GET /api/jobs/{id}/metrics", c.handleJobMetrics)
	mux.HandleFunc("GET /api/jobs/{id}/files", c.handleJobFiles)

	// Notifiers & Notifications
	mux.HandleFunc("GET /api/notifiers", c.handleListNotifiers)
	mux.HandleFunc("POST /api/notifiers", c.handleUpsertNotifier)
	mux.HandleFunc("POST /api/notifiers/{name}/test", c.handleTestNotifier)
	mux.HandleFunc("DELETE /api/notifiers/{name}", c.handleDeleteNotifier)
	mux.HandleFunc("GET /api/notifications", c.handleListNotifications)
	mux.HandleFunc("PUT /api/notifications/archive", c.handleArchiveNotifications)

	// Settings
	mux.HandleFunc("GET /api/settings", c.handleGetSettings)
	mux.HandleFunc("PUT /api/settings", c.handleUpdateSettings)

	// Global SSE stream
	mux.HandleFunc("GET /api/events", c.handleEvents)

	if c.cfg.StaticHandler != nil {
		mux.Handle("/", c.cfg.StaticHandler)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		mux.ServeHTTP(w, r)
	})
}

// --- Nodes handlers ---

func (c *Controller) handleListSSHHosts(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"hosts": transport.ListSSHConfigHosts(),
	})
}

func (c *Controller) handleStatus(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	batch, job, all := q.Get("batch_id"), q.Get("job_id"), q.Get("all")
	if (q.Has("batch_id") && batch == "") || (q.Has("job_id") && job == "") || (q.Has("all") && all != "1") ||
		(batch != "" && job != "") || (all != "" && (batch != "" || job != "")) {
		writeJSONError(w, http.StatusBadRequest, "specify at most one of batch_id, job_id or all=1")
		return
	}
	status, err := c.store.Status(r.Context(), batch, job, all == "1")
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (c *Controller) handleListNodes(w http.ResponseWriter, r *http.Request) {
	nodes, err := c.store.ListNodes(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	if nodes == nil {
		nodes = []*model.Node{}
	}
	for _, node := range nodes {
		c.decorateNode(node)
	}
	writeJSON(w, http.StatusOK, nodes)
}

type nodePayload struct {
	ID           string            `json:"id"`
	Kind         model.NodeKind    `json:"kind"`
	WorkerURL    string            `json:"worker_url"`
	Token        string            `json:"token"`
	RotateToken  bool              `json:"rotate_token"`
	SSHHost      string            `json:"ssh_host"`
	SSHUser      *string           `json:"ssh_user"`
	SSHPort      *int              `json:"ssh_port"`
	AuthMode     model.AuthMode    `json:"auth_mode"`
	Password     string            `json:"password"`
	WorkRoot     string            `json:"work_root"`
	ResourceRoot *string           `json:"resource_root"`
	DataDir      string            `json:"data_dir"`
	NvidiaSMI    string            `json:"nvidia_smi"`
	Priority     *int              `json:"priority"`
	IsDefault    *bool             `json:"is_default"`
	Enabled      *bool             `json:"enabled"`
	Tags         []string          `json:"tags"`
	Env          map[string]string `json:"env"`
	WorkerPort   int               `json:"worker_port"`
}

func (c *Controller) handleCreateNode(w http.ResponseWriter, r *http.Request) {
	var req nodePayload
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	root, err := resourceRoot(req.Kind, "", req.ResourceRoot)
	if err != nil {
		writeErr(w, err)
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	var sshUser string
	if req.SSHUser != nil {
		sshUser = *req.SSHUser
	}
	var sshPort int
	if req.SSHPort != nil {
		sshPort = *req.SSHPort
	}
	token := randomHex(16)
	workerURL := transport.NormalizeWorkerURL(req.WorkerURL)
	workRoot := req.WorkRoot
	dataDir := req.DataDir
	if req.Kind == model.NodeKindDirect {
		if workerURL == "" {
			writeJSONError(w, http.StatusBadRequest, "worker_url is required for direct node")
			return
		}
		if workRoot == "" {
			workRoot = "workspaces"
		}
		if dataDir == "" {
			dataDir = "data"
		}
		switch {
		case strings.TrimSpace(req.Token) != "":
			token = strings.TrimSpace(req.Token)
		case req.Password != "":
			enrolled, err := transport.EnrollDirectWorker(r.Context(), workerURL, req.Password, c.controllerClientID(r.Context()), req.RotateToken)
			if err != nil {
				writeJSONError(w, http.StatusBadGateway, fmt.Sprintf("enroll direct worker: %v", err))
				return
			}
			token = enrolled.Token
		default:
			writeJSONError(w, http.StatusBadRequest, "token or password is required for direct node")
			return
		}
	}

	var priority int
	if req.Priority != nil {
		priority = *req.Priority
	}
	var isDefault bool
	if req.IsDefault != nil {
		isDefault = *req.IsDefault
	}
	n := &model.Node{
		ID:           req.ID,
		Kind:         req.Kind,
		WorkerURL:    workerURL,
		SSHHost:      req.SSHHost,
		SSHUser:      sshUser,
		SSHPort:      sshPort,
		AuthMode:     req.AuthMode,
		PasswordEnc:  req.Password,
		WorkRoot:     workRoot,
		ResourceRoot: root,
		DataDir:      dataDir,
		NvidiaSMI:    req.NvidiaSMI,
		Priority:     priority,
		IsDefault:    isDefault,
		Enabled:      enabled,
		Tags:         req.Tags,
		Env:          req.Env,
		Token:        token,
		WorkerPort:   req.WorkerPort,
		Status:       model.NodeStatusOffline,
	}
	if err := c.store.CreateNode(r.Context(), n); err != nil {
		writeErr(w, err)
		return
	}
	if n.IsDefault {
		_ = c.store.SetDefaultNode(r.Context(), n.ID)
	}
	c.publishNode(n)
	writeJSON(w, http.StatusCreated, n)
}

func (c *Controller) handleUpdateNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	nc := c.connection(id)
	nc.Lock()
	defer nc.Unlock()
	existing, err := c.store.GetNode(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	var req nodePayload
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	prevKind, prevResourceRoot, prevDataDir, prevWorkerURL, prevSSHHost := existing.Kind, existing.ResourceRoot, existing.DataDir, existing.WorkerURL, existing.SSHHost
	if req.Kind != "" {
		existing.Kind = req.Kind
	}
	existing.ResourceRoot, err = resourceRoot(existing.Kind, existing.ResourceRoot, req.ResourceRoot)
	if err != nil {
		writeErr(w, err)
		return
	}
	if req.WorkerURL != "" {
		existing.WorkerURL = transport.NormalizeWorkerURL(req.WorkerURL)
	}
	if req.SSHHost != "" {
		existing.SSHHost = req.SSHHost
	}
	if req.SSHUser != nil {
		existing.SSHUser = *req.SSHUser
	}
	if req.SSHPort != nil {
		existing.SSHPort = *req.SSHPort
	}
	if req.AuthMode != "" {
		existing.AuthMode = req.AuthMode
	}
	if req.Password != "" {
		existing.PasswordEnc = req.Password
	}
	if existing.Kind == model.NodeKindDirect {
		if strings.TrimSpace(req.Token) != "" {
			existing.Token = strings.TrimSpace(req.Token)
		} else if req.Password != "" || (req.RotateToken && existing.PasswordEnc != "") {
			pwd := req.Password
			if pwd == "" {
				pwd = existing.PasswordEnc
			}
			enrolled, err := transport.EnrollDirectWorker(r.Context(), existing.WorkerURL, pwd, c.controllerClientID(r.Context()), req.RotateToken)
			if err != nil {
				writeJSONError(w, http.StatusBadGateway, fmt.Sprintf("enroll direct worker: %v", err))
				return
			}
			existing.Token = enrolled.Token
		}
	}
	if req.WorkRoot != "" {
		existing.WorkRoot = req.WorkRoot
	}
	if req.DataDir != "" {
		existing.DataDir = req.DataDir
	}
	if req.NvidiaSMI != "" {
		existing.NvidiaSMI = req.NvidiaSMI
	}
	if req.Priority != nil {
		existing.Priority = *req.Priority
	}
	if req.IsDefault != nil {
		existing.IsDefault = *req.IsDefault
	}
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	if req.Tags != nil {
		existing.Tags = req.Tags
	}
	if req.Env != nil {
		existing.Env = req.Env
	}
	if req.WorkerPort > 0 {
		existing.WorkerPort = req.WorkerPort
	}
	if err := c.store.UpdateNode(r.Context(), existing); err != nil {
		writeErr(w, err)
		return
	}
	if req.IsDefault != nil && *req.IsDefault {
		_ = c.store.SetDefaultNode(r.Context(), existing.ID)
	}
	if existing.Kind != prevKind || existing.ResourceRoot != prevResourceRoot ||
		existing.DataDir != prevDataDir || existing.WorkerURL != prevWorkerURL || existing.SSHHost != prevSSHHost {
		c.storage.invalidate(id)
	}
	c.publishNode(existing)
	writeJSON(w, http.StatusOK, existing)
}

func (c *Controller) handleDeleteNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	nc := c.connection(id)
	nc.interrupt()
	nc.Lock()
	defer nc.Unlock()
	nc.reset()
	c.transport.StopNode(id, true)
	c.clearNodeStatus(id)
	if err := c.store.DeleteNode(r.Context(), id); err != nil {
		writeErr(w, err)
		return
	}
	c.storage.invalidate(id)
	writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
}

func (c *Controller) handleStartNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	nc := c.connection(id)
	nc.Lock()
	defer nc.Unlock()
	node, err := c.store.GetNode(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	if err := c.connectNode(r.Context(), node, nc); err != nil {
		writeJSONError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, node)
}

func (c *Controller) handleStopNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	nc := c.connection(id)
	nc.interrupt()
	nc.Lock()
	defer nc.Unlock()
	node, err := c.store.GetNode(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	node.AutoConnect = false
	node.Status = model.NodeStatusOffline
	node.LastError = ""
	if err := c.store.UpdateNode(r.Context(), node); err != nil {
		writeErr(w, err)
		return
	}
	nc.reset()
	c.transport.StopNode(id, true)
	c.clearNodeStatus(id)
	c.publishNode(node)
	writeJSON(w, http.StatusOK, node)
}

func (c *Controller) handlePauseNode(paused bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		nc := c.connection(id)
		nc.Lock()
		defer nc.Unlock()
		node, err := c.store.GetNode(r.Context(), id)
		if err != nil {
			writeErr(w, err)
			return
		}
		node.Paused = paused
		if err := c.store.UpdateNode(r.Context(), node); err != nil {
			writeErr(w, err)
			return
		}
		c.publishNode(node)
		writeJSON(w, http.StatusOK, node)
	}
}

func (c *Controller) handleSetDefaultNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := c.store.SetDefaultNode(r.Context(), id); err != nil {
		writeErr(w, err)
		return
	}
	node, err := c.store.GetNode(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	c.publishNode(node)
	writeJSON(w, http.StatusOK, node)
}

func (c *Controller) handleNodeUsage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	hours := 1
	if raw := r.URL.Query().Get("hours"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil {
			hours = v
		}
	}
	if hours < 1 {
		hours = 1
	}
	if hours > 24 {
		hours = 24
	}
	since := model.NowUnix() - int64(hours)*3600
	usage, err := c.store.ListNodeUsage(r.Context(), id, since)
	if err != nil {
		writeErr(w, err)
		return
	}
	if usage == nil {
		usage = []*model.NodeUsage{}
	}
	writeJSON(w, http.StatusOK, usage)
}

func (c *Controller) handleTestNode(w http.ResponseWriter, r *http.Request) {
	var req nodePayload
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	start := time.Now()

	type testResult struct {
		OK          bool    `json:"ok"`
		Arch        string  `json:"arch,omitempty"`
		GPUCount    int     `json:"gpu_count"`
		DiskFreeGB  float64 `json:"disk_free_gb"`
		LatencyMS   int64   `json:"latency_ms"`
		ResolvedSSH string  `json:"resolved_ssh,omitempty"`
		Error       string  `json:"error,omitempty"`
	}

	if req.Kind == "" || req.Kind == model.NodeKindLocal {
		det := gpu.NewDetector(req.NvidiaSMI)
		gpus, _ := det.Detect(r.Context())
		dir := req.WorkRoot
		if dir == "" {
			dir = req.DataDir
		}
		if dir == "" {
			dir = c.cfg.DataDir
		}
		if strings.HasPrefix(dir, "~/") || dir == "~" {
			if home, err := os.UserHomeDir(); err == nil {
				if dir == "~" {
					dir = home
				} else {
					dir = home + dir[1:]
				}
			}
		}
		probe := filepath.Clean(dir)
		for probe != "" && probe != "/" && probe != "." {
			if _, err := os.Stat(probe); err == nil {
				break
			}
			parent := filepath.Dir(probe)
			if parent == probe {
				break
			}
			probe = parent
		}
		diskFree := diskFreeGB(probe)
		writeJSON(w, http.StatusOK, testResult{
			OK:         true,
			Arch:       runtime.GOARCH,
			GPUCount:   len(gpus),
			DiskFreeGB: diskFree,
			LatencyMS:  time.Since(start).Milliseconds(),
		})
		return
	}
	if req.Kind == model.NodeKindDirect {
		workerURL := transport.NormalizeWorkerURL(req.WorkerURL)
		if workerURL == "" {
			writeJSON(w, http.StatusOK, testResult{
				OK:        false,
				LatencyMS: time.Since(start).Milliseconds(),
				Error:     "worker_url is required",
			})
			return
		}
		tok := strings.TrimSpace(req.Token)
		if tok == "" && req.ID != "" {
			if existing, err := c.store.GetNode(r.Context(), req.ID); err == nil && existing.Kind == model.NodeKindDirect {
				tok = existing.Token
			}
		}
		if tok == "" && req.Password != "" {
			enrolled, err := transport.EnrollDirectWorker(r.Context(), workerURL, req.Password, c.controllerClientID(r.Context()), false)
			if err != nil {
				writeJSON(w, http.StatusOK, testResult{
					OK:        false,
					LatencyMS: time.Since(start).Milliseconds(),
					Error:     err.Error(),
				})
				return
			}
			tok = enrolled.Token
		}
		if tok == "" {
			writeJSON(w, http.StatusOK, testResult{
				OK:        false,
				LatencyMS: time.Since(start).Milliseconds(),
				Error:     "token or password is required",
			})
			return
		}
		client := transport.NewHTTPWorkerClient(workerURL, tok, nil)
		health, err := c.transport.CheckHealth(r.Context(), client)
		if err != nil {
			writeJSON(w, http.StatusOK, testResult{
				OK:        false,
				LatencyMS: time.Since(start).Milliseconds(),
				Error:     err.Error(),
			})
			return
		}
		status, err := client.Status(r.Context())
		if err != nil {
			writeJSON(w, http.StatusOK, testResult{
				OK:        false,
				LatencyMS: time.Since(start).Milliseconds(),
				Error:     err.Error(),
			})
			return
		}
		writeJSON(w, http.StatusOK, testResult{
			OK:         true,
			Arch:       health.Arch,
			GPUCount:   len(status.GPUs),
			DiskFreeGB: status.DiskFreeGB,
			LatencyMS:  time.Since(start).Milliseconds(),
		})
		return
	}

	if req.SSHHost == "" {
		writeJSON(w, http.StatusOK, testResult{
			OK:        false,
			LatencyMS: time.Since(start).Milliseconds(),
			Error:     "ssh_host is required",
		})
		return
	}

	var sshUser string
	if req.SSHUser != nil {
		sshUser = *req.SSHUser
	}
	var sshPort int
	if req.SSHPort != nil {
		sshPort = *req.SSHPort
	}
	target := req.SSHHost
	if sshUser != "" {
		target = sshUser + "@" + req.SSHHost
	}
	args := []string{"-o", "ConnectTimeout=8"}
	if req.AuthMode != model.AuthModePassword {
		args = append(args, "-o", "BatchMode=yes")
	}
	if sshPort > 0 && sshPort != 22 {
		args = append(args, "-p", strconv.Itoa(sshPort))
	}
	nvidiaBin := req.NvidiaSMI
	if nvidiaBin == "" {
		nvidiaBin = "nvidia-smi"
	}
	probeDir := req.WorkRoot
	if probeDir == "" {
		probeDir = req.DataDir
	}
	if probeDir == "" {
		probeDir = "$HOME"
	} else if strings.HasPrefix(probeDir, "~/") {
		probeDir = `"$HOME/` + probeDir[2:] + `"`
	} else if probeDir == "~" {
		probeDir = `"$HOME"`
	} else {
		probeDir = `"` + strings.ReplaceAll(probeDir, `"`, `\"`) + `"`
	}
	probeCmd := fmt.Sprintf(
		`uname -m; echo "---"; (%s -L 2>/dev/null | wc -l) || echo 0; echo "---"; d=%s; while [ ! -e "$d" ] && [ "$d" != "/" ] && [ "$d" != "." ]; do d=$(dirname "$d"); done; (df -BG --output=avail "$d" 2>/dev/null || df -BG --output=avail "$HOME" 2>/dev/null || df -BG --output=avail / 2>/dev/null) | tail -1 || echo 0G`,
		nvidiaBin, probeDir,
	)
	args = append(args, target, probeCmd)

	probeCtx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	resolvedSSH := transport.ResolveSSHConfig(probeCtx, req.SSHHost, sshUser, sshPort)
	cmd := exec.CommandContext(probeCtx, "ssh", args...)
	var cleanup func()
	if req.AuthMode == model.AuthModePassword && req.Password != "" {
		selfBin, _ := os.Executable()
		if extraEnv, cfn, err := transport.PrepareAskpassEnv(selfBin, req.Password); err == nil {
			cmd.Env = append(os.Environ(), extraEnv...)
			cleanup = cfn
		}
	}
	if cleanup != nil {
		defer cleanup()
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg == "" {
			errMsg = err.Error()
		}
		writeJSON(w, http.StatusOK, testResult{
			OK:          false,
			LatencyMS:   time.Since(start).Milliseconds(),
			ResolvedSSH: resolvedSSH,
			Error:       errMsg,
		})
		return
	}

	parts := strings.Split(stdout.String(), "---")
	var arch string
	var gpuCount int
	var diskFree float64
	if len(parts) >= 1 {
		arch = strings.TrimSpace(parts[0])
	}
	if len(parts) >= 2 {
		gpuCount, _ = strconv.Atoi(strings.TrimSpace(parts[1]))
	}
	if len(parts) >= 3 {
		dfStr := strings.TrimSpace(parts[2])
		dfStr = strings.TrimSuffix(dfStr, "G")
		diskFree, _ = strconv.ParseFloat(strings.TrimSpace(dfStr), 64)
	}

	writeJSON(w, http.StatusOK, testResult{
		OK:          true,
		Arch:        arch,
		GPUCount:    gpuCount,
		DiskFreeGB:  diskFree,
		LatencyMS:   time.Since(start).Milliseconds(),
		ResolvedSSH: resolvedSSH,
	})
}

// --- Batches handlers ---

func (c *Controller) handleListBatches(w http.ResponseWriter, r *http.Request) {
	var archived *bool
	if raw := r.URL.Query().Get("archived"); raw != "" {
		v := raw == "1" || raw == "true"
		archived = &v
	}
	batches, err := c.store.ListBatches(r.Context(), archived)
	if err != nil {
		writeErr(w, err)
		return
	}
	if batches == nil {
		batches = []*model.Batch{}
	}
	writeJSON(w, http.StatusOK, batches)
}

func (c *Controller) handleGetBatch(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	batch, err := c.store.GetBatch(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	if r.URL.Query().Get("compact") == "1" {
		writeJSON(w, http.StatusOK, map[string]any{"batch": batch})
		return
	}
	jobs, err := c.store.ListJobs(r.Context(), store.JobFilter{BatchID: id})
	if err != nil {
		writeErr(w, err)
		return
	}
	if jobs == nil {
		jobs = []*model.Job{}
	}
	c.attachQueueReasons(jobs...)
	writeJSON(w, http.StatusOK, map[string]any{
		"batch": batch,
		"jobs":  jobs,
	})
}

func (c *Controller) handleArchiveCompletedBatches(w http.ResponseWriter, r *http.Request) {
	var req struct {
		All      bool     `json:"all"`
		BatchIDs []string `json:"batch_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.All == (req.BatchIDs != nil) {
		writeJSONError(w, http.StatusBadRequest, "provide either all=true or batch_ids")
		return
	}
	ids, err := c.archiveCompletedBatches(r.Context(), req.BatchIDs, nil)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"archived": ids, "count": len(ids)})
}

func (c *Controller) handleArchiveBatch(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := c.store.ArchiveCompletedBatches(r.Context(), []string{id}, nil); err != nil {
		writeErr(w, err)
		return
	}
	batch, err := c.store.GetBatch(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	if !batch.Archived {
		writeJSONError(w, http.StatusConflict, "only non-empty batches with all jobs finished can be archived")
		return
	}
	c.events.Publish("batch_updated", batch)
	writeJSON(w, http.StatusOK, batch)
}

func (c *Controller) handleUnarchiveBatch(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	batch, err := c.store.RestoreBatch(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	c.events.Publish("batch_updated", batch)
	writeJSON(w, http.StatusOK, batch)
}

type batchOptions struct {
	TTLSec            int64                    `json:"ttl_sec"`
	BatchID           string                   `json:"batch_id"`
	ProjectDir        string                   `json:"project_dir"`
	OnFailure         model.BatchFailurePolicy `json:"on_failure"`
	NotifyOn          model.NotifyPolicy       `json:"notify_on"`
	NotifierRef       string                   `json:"notifier_ref"`
	NotifyDebounceSec int                      `json:"notify_debounce_sec"`
}

type createJobRequest struct {
	model.JobOptions
	Name     string `json:"name"`
	Priority *int   `json:"priority"`
}

type submitBatchRequest struct {
	batchOptions
	Priority *int               `json:"priority"`
	Jobs     []createJobRequest `json:"jobs"`
}

func (c *Controller) handleCreateJob(w http.ResponseWriter, r *http.Request) {
	var req struct {
		batchOptions
		createJobRequest
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	// project_dir is the creation default. Only an explicit work_dir
	// overrides the stored project on a single-job append.
	if req.ProjectDir == "" && req.WorkDir != nil {
		req.ProjectDir = *req.WorkDir
	}
	var batchPriority int
	if req.Priority != nil {
		batchPriority = *req.Priority
	}
	jobs, err := c.submitJobs(r.Context(), req.batchOptions, batchPriority, []createJobRequest{req.createJobRequest})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, jobs[0])
}

func (c *Controller) handleSubmitBatch(w http.ResponseWriter, r *http.Request) {
	var req submitBatchRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	// An explicit project or priority in a batch file applies to its rows
	// without changing the stored defaults for subsequent submissions.
	if req.ProjectDir != "" {
		for i := range req.Jobs {
			if req.Jobs[i].WorkDir == nil {
				req.Jobs[i].WorkDir = &req.ProjectDir
			}
		}
	}
	var batchPriority int
	if req.Priority != nil {
		batchPriority = *req.Priority
		for i := range req.Jobs {
			if req.Jobs[i].Priority == nil {
				req.Jobs[i].Priority = req.Priority
			}
		}
	}
	jobs, err := c.submitJobs(r.Context(), req.batchOptions, batchPriority, req.Jobs)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"batch_id": jobs[0].BatchID, "jobs": jobs})
}

func (c *Controller) submitJobs(ctx context.Context, opts batchOptions, batchPriority int, requests []createJobRequest) ([]*model.Job, error) {
	settings := c.getSettings()
	if opts.BatchID == "" {
		opts.BatchID = "b-" + randomHex(4)
	}
	if !model.ValidPathComponent(opts.BatchID) {
		return nil, fmt.Errorf("%w: batch ID must be a single directory name", model.ErrInvalidInput)
	}
	if opts.OnFailure == "" {
		opts.OnFailure = model.BatchFailurePolicy(settings.DefaultOnFailure)
	}
	if opts.NotifyOn == "" {
		opts.NotifyOn = model.NotifyPolicy(settings.DefaultNotifyOn)
	}
	if !isValidNotifyOn(string(opts.NotifyOn)) {
		return nil, fmt.Errorf("%w: notify_on must be smart, batch_only, every_job, failure_only, or none", model.ErrInvalidInput)
	}
	if opts.NotifyDebounceSec == 0 {
		opts.NotifyDebounceSec = settings.DefaultNotifyDebounceSec
	}
	projectDir, err := model.SourceDir(opts.ProjectDir)
	if err != nil {
		return nil, err
	}
	batch := &model.Batch{
		ID: opts.BatchID, ProjectDir: projectDir, Priority: batchPriority, TTLSec: opts.TTLSec,
		OnFailure: opts.OnFailure, NotifyOn: opts.NotifyOn,
		NotifierRef: opts.NotifierRef, NotifyDebounceSec: opts.NotifyDebounceSec,
	}
	jobs := make([]*model.Job, 0, len(requests))
	submissions := make([]store.JobSubmission, 0, len(requests))
	for _, req := range requests {
		if req.Name == "" {
			req.Name = "job-" + randomHex(3)
		}
		if !model.ValidPathComponent(req.Name) {
			return nil, fmt.Errorf("%w: job name must be a single directory name", model.ErrInvalidInput)
		}
		var priority int
		if req.Priority != nil {
			priority = *req.Priority
		}
		job := &model.Job{ID: "j-" + randomHex(6), BatchID: batch.ID, Name: req.Name, Priority: priority, MaxRetries: settings.DefaultMaxRetries}
		jobs = append(jobs, job)
		submissions = append(submissions, store.JobSubmission{Job: job, Options: req.JobOptions, InheritPriority: req.Priority == nil})
	}
	restored, err := c.store.SubmitJobs(ctx, batch, submissions)
	if err != nil {
		return nil, err
	}
	c.publishQueuedJobs(restored, jobs...)
	return jobs, nil
}

func (c *Controller) publishQueuedJobs(restored *model.Batch, jobs ...*model.Job) {
	if restored != nil {
		c.events.Publish("batch_updated", restored)
	}
	for _, job := range jobs {
		c.events.Publish("job_updated", job)
	}
}

func (c *Controller) handleListJobs(w http.ResponseWriter, r *http.Request) {
	filter := store.JobFilter{
		BatchID: r.URL.Query().Get("batch_id"),
		Status:  model.JobStatus(r.URL.Query().Get("status")),
	}
	jobs, err := c.store.ListJobs(r.Context(), filter)
	if err != nil {
		writeErr(w, err)
		return
	}
	if jobs == nil {
		jobs = []*model.Job{}
	}
	c.attachQueueReasons(jobs...)
	writeJSON(w, http.StatusOK, jobs)
}

func (c *Controller) handleGetJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	job, err := c.store.GetJob(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	c.attachQueueReasons(job)
	writeJSON(w, http.StatusOK, job)
}

type cancelOutcome int

const (
	cancelAlreadyTerminal cancelOutcome = iota
	cancelCancelled
	cancelCancelling
	cancelCollecting
)

type cancelRequest struct {
	Source         string `json:"source"`
	AcknowledgedBy string `json:"acknowledged_by"`
}

func decodeCancelRequest(r *http.Request, dst any, req *cancelRequest) error {
	if r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
			return err
		}
	}
	if req.Source != "" && (req.Source != "web" || req.AcknowledgedBy != "") {
		return errors.New("source must be web and cannot be combined with acknowledged_by")
	}
	return nil
}

func (c *Controller) cancelSingleJob(ctx context.Context, id string, batch *model.Batch, source, acknowledgedBy string) (*model.Job, cancelOutcome, int, error) {
	lock := c.dispatchLock(id)
	lock.Lock()
	defer lock.Unlock()
	job, err := c.store.GetJob(ctx, id)
	if err != nil {
		return nil, cancelAlreadyTerminal, 0, err
	}
	if job.Status.IsTerminal() {
		return job, cancelAlreadyTerminal, http.StatusOK, nil
	}
	if job.Status == model.JobStatusCollecting {
		return job, cancelCollecting, http.StatusConflict, nil
	}
	settings := c.getSettings()
	// Only record a new suppression so a failed duplicate request cannot
	// roll back a cancellation already accepted by the worker.
	silent := !job.SilentCancel && source == "web" && !settings.NotifyOnWebCancel
	if name, target := model.ParseNotifierRef(acknowledgedBy); name != "" && target != "" && !job.SilentCancel {
		if batch == nil {
			batch, err = c.store.GetBatch(ctx, job.BatchID)
			if err != nil {
				return nil, cancelAlreadyTerminal, 0, err
			}
		}
		receiver, destination := model.ParseNotifierRef(batch.NotifierRef)
		silent = name == receiver && target == destination
	}
	// Worker-queued jobs, like running ones, become terminal on acknowledgement.
	if job.AwaitingDispatch() || job.Status == model.JobStatusSyncing {
		job.SilentCancel = job.SilentCancel || silent
		job.Status = model.JobStatusCancelled
		job.FinishedAt = model.NowUnix()
		if err := c.store.UpdateJob(ctx, job); err != nil {
			return nil, cancelAlreadyTerminal, 0, err
		}
		c.events.Publish("job_updated", job)
		c.handleJobTerminal(ctx, job)
		return job, cancelCancelled, http.StatusOK, nil
	}
	client, ok := c.transport.Client(job.AssignedNode)
	if !ok || job.ExecutionID == "" {
		return job, cancelAlreadyTerminal, http.StatusServiceUnavailable, errors.New("worker unavailable")
	}
	if silent {
		if err := c.store.SetSilentCancel(ctx, job, true); err != nil {
			return nil, cancelAlreadyTerminal, 0, err
		}
	}
	if err := client.Cancel(ctx, job.ExecutionID, settings.CancelGraceSeconds); err != nil {
		if silent {
			_ = c.store.SetSilentCancel(context.WithoutCancel(ctx), job, false)
		}
		return job, cancelAlreadyTerminal, http.StatusBadGateway, err
	}
	return job, cancelCancelling, http.StatusAccepted, nil
}

func (c *Controller) handleCancelJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var request cancelRequest
	if err := decodeCancelRequest(r, &request, &request); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	job, outcome, code, err := c.cancelSingleJob(r.Context(), id, nil, request.Source, request.AcknowledgedBy)
	if err != nil {
		if code != 0 {
			writeJSONError(w, code, err.Error())
		} else {
			writeErr(w, err)
		}
		return
	}
	switch outcome {
	case cancelCancelling:
		writeJSON(w, http.StatusAccepted, map[string]string{"id": job.ID, "job_id": job.ID, "status": "cancelling"})
	case cancelCollecting:
		writeJSONError(w, http.StatusConflict, "job is already collecting outputs")
	default:
		writeJSON(w, http.StatusOK, job)
	}
}

func (c *Controller) handleCancelBatch(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var request struct {
		cancelRequest
		Archive bool `json:"archive"`
	}
	if err := decodeCancelRequest(r, &request, &request.cancelRequest); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	batch, err := c.store.GetBatch(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	jobs, err := c.store.ListJobs(r.Context(), store.JobFilter{BatchID: id})
	if err != nil {
		writeErr(w, err)
		return
	}
	// Cancel queued and syncing jobs before running ones so stopping a running
	// job cannot free a slot and dispatch another job from the same batch.
	var firstWave, secondWave []*model.Job
	for _, j := range jobs {
		if j.Status.IsTerminal() {
			continue
		}
		if j.AwaitingDispatch() || j.Status == model.JobStatusSyncing {
			firstWave = append(firstWave, j)
		} else {
			secondWave = append(secondWave, j)
		}
	}
	resp := model.CancelBatchResponse{BatchID: id}
	for _, wave := range [][]*model.Job{firstWave, secondWave} {
		for _, j := range wave {
			_, outcome, _, err := c.cancelSingleJob(r.Context(), j.ID, batch, request.Source, request.AcknowledgedBy)
			if err != nil {
				resp.Errors = append(resp.Errors, fmt.Sprintf("%s: %v", j.Name, err))
				continue
			}
			switch outcome {
			case cancelCancelled:
				resp.Cancelled++
			case cancelCancelling:
				resp.Cancelling++
			case cancelCollecting:
				resp.Collecting++
			}
		}
	}
	if latest, err := c.store.GetBatch(r.Context(), id); err == nil && latest.Archived {
		resp.Archived = true
	} else if request.Archive && resp.Cancelling == 0 && resp.Collecting == 0 && len(resp.Errors) == 0 {
		if archived, err := c.archiveCompletedBatches(r.Context(), []string{id}, nil); err != nil {
			resp.Errors = append(resp.Errors, fmt.Sprintf("archive: %v", err))
		} else if len(archived) == 1 {
			resp.Archived = true
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (c *Controller) handleRetryJob(w http.ResponseWriter, r *http.Request) {
	// Serialize requeue and event publication with edits and placement.
	c.queueMu.Lock()
	job, restored, err := c.store.RetryJob(r.Context(), r.PathValue("id"))
	if err == nil {
		c.publishQueuedJobs(restored, job)
	}
	c.queueMu.Unlock()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (c *Controller) handlePriorityJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Priority int `json:"priority"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	c.queueMu.Lock()
	job, err := c.store.SetQueuedPriority(r.Context(), id, body.Priority)
	if err == nil {
		c.queueRevision++
		c.events.Publish("queue_reordered", map[string]int{id: body.Priority})
	}
	c.queueMu.Unlock()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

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
		candidates = append(candidates,
			filepath.Join(job.OutputDir, "output.log"),
			filepath.Join(job.OutputDir, "console.log"),
		)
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
				return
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

	if download && !info.IsDir() {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filepath.Base(targetPath)))
		http.ServeFile(w, r, targetPath)
		return
	}

	if !info.IsDir() {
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

// --- Notifiers handlers ---

func (c *Controller) handleListNotifiers(w http.ResponseWriter, r *http.Request) {
	list, err := c.store.ListNotifiers(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	if list == nil {
		list = []*model.Notifier{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (c *Controller) handleUpsertNotifier(w http.ResponseWriter, r *http.Request) {
	var n model.Notifier
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&n); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := c.store.UpsertNotifier(r.Context(), &n); err != nil {
		writeErr(w, err)
		return
	}
	// Keep command templates and webhook credentials out of the event stream.
	c.events.Publish("notifiers_changed", nil)
	writeJSON(w, http.StatusOK, n)
}

func (c *Controller) handleDeleteNotifier(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := c.store.DeleteNotifier(r.Context(), name); err != nil {
		writeErr(w, err)
		return
	}
	c.events.Publish("notifiers_changed", nil)
	writeJSON(w, http.StatusOK, map[string]string{"deleted": name})
}

func (c *Controller) handleTestNotifier(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	err := c.notify.SendTest(r.Context(), name)
	if errors.Is(err, model.ErrNotFound) {
		writeErr(w, err)
		return
	}
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (c *Controller) handleListNotifications(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	filter := store.NotificationFilter{BatchID: q.Get("batch_id"), Limit: 100}
	if raw := q.Get("limit"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v <= 0 {
			writeJSONError(w, http.StatusBadRequest, "limit must be a positive integer")
			return
		}
		filter.Limit = v
	}
	if raw := q.Get("before_id"); raw != "" {
		v, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || v <= 0 {
			writeJSONError(w, http.StatusBadRequest, "before_id must be a positive integer")
			return
		}
		filter.BeforeID = v
	}
	if raw := q.Get("archived"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "archived must be true or false")
			return
		}
		filter.Archived = &v
	}
	logs, err := c.store.ListNotificationLogs(r.Context(), filter)
	if err != nil {
		writeErr(w, err)
		return
	}
	if logs == nil {
		logs = []*model.NotificationLog{}
	}
	writeJSON(w, http.StatusOK, logs)
}

func (c *Controller) handleArchiveNotifications(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs      []int64 `json:"ids"`
		Archived *bool   `json:"archived"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Archived == nil {
		writeJSONError(w, http.StatusBadRequest, "provide ids and archived")
		return
	}
	count, err := c.store.SetNotificationsArchived(r.Context(), req.IDs, *req.Archived)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"count": count})
}

// --- Global SSE handler ---

func (c *Controller) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSONError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Connection", "keep-alive")

	ch, unsub := c.events.Subscribe()
	defer unsub()
	flusher.Flush()

	keepalive := time.NewTicker(25 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepalive.C:
			if _, err := w.Write([]byte(": keepalive\n\n")); err != nil {
				return
			}
			flusher.Flush()
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if _, err := w.Write(formatSSE(ev)); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func writeErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errWorkerOffline), errors.Is(err, errWorkerUpgrading):
		writeJSONError(w, http.StatusServiceUnavailable, err.Error())
	case errors.Is(err, model.ErrNotFound):
		writeJSONError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, model.ErrAlreadyExists), errors.Is(err, model.ErrConflict):
		writeJSONError(w, http.StatusConflict, err.Error())
	case errors.Is(err, model.ErrInvalidInput), errors.Is(err, model.ErrCycleDetected):
		writeJSONError(w, http.StatusBadRequest, err.Error())
	default:
		writeJSONError(w, http.StatusInternalServerError, err.Error())
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	// Stamp JSON responses at the source. A reverse proxy may supply its own Date.
	w.Header().Set("Tarmac-Time", strconv.FormatInt(time.Now().UnixMilli(), 10))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
