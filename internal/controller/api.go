package controller

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/gpu"
	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
	"github.com/ZiyuZ/Tarmac/internal/transport"
)

func (c *Controller) routes() *http.ServeMux {
	mux := http.NewServeMux()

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

	// Batches
	mux.HandleFunc("GET /api/batches", c.handleListBatches)
	mux.HandleFunc("GET /api/batches/{id}", c.handleGetBatch)
	mux.HandleFunc("GET /api/batches/{id}/metrics-summary", c.handleBatchMetricsSummary)
	mux.HandleFunc("POST /api/batches/{id}/archive", c.handleArchiveBatch)
	mux.HandleFunc("POST /api/batches/{id}/unarchive", c.handleUnarchiveBatch)
	mux.HandleFunc("POST /api/batches/submit", c.handleSubmitBatch)

	// Jobs
	mux.HandleFunc("POST /api/jobs", c.handleCreateJob)
	mux.HandleFunc("GET /api/jobs", c.handleListJobs)
	mux.HandleFunc("GET /api/jobs/{id}", c.handleGetJob)
	mux.HandleFunc("POST /api/jobs/{id}/cancel", c.handleCancelJob)
	mux.HandleFunc("POST /api/jobs/{id}/retry", c.handleRetryJob)
	mux.HandleFunc("POST /api/jobs/{id}/priority", c.handlePriorityJob)
	mux.HandleFunc("POST /api/jobs/{id}/reorder", c.handleReorderJob)
	mux.HandleFunc("GET /api/jobs/{id}/logs", c.handleJobLogs)
	mux.HandleFunc("GET /api/jobs/{id}/metrics", c.handleJobMetrics)
	mux.HandleFunc("GET /api/jobs/{id}/files", c.handleJobFiles)

	// Notifiers & Notifications
	mux.HandleFunc("GET /api/notifiers", c.handleListNotifiers)
	mux.HandleFunc("POST /api/notifiers", c.handleUpsertNotifier)
	mux.HandleFunc("POST /api/notifiers/{name}/test", c.handleTestNotifier)
	mux.HandleFunc("DELETE /api/notifiers/{name}", c.handleDeleteNotifier)
	mux.HandleFunc("GET /api/notifications", c.handleListNotifications)

	// Settings
	mux.HandleFunc("GET /api/settings", c.handleGetSettings)
	mux.HandleFunc("PUT /api/settings", c.handleUpdateSettings)

	// Global SSE stream
	mux.HandleFunc("GET /api/events", c.handleEvents)

	if c.cfg.StaticHandler != nil {
		mux.Handle("/", c.cfg.StaticHandler)
	}
	return mux
}

// --- Nodes handlers ---

func (c *Controller) handleListSSHHosts(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"hosts": transport.ListSSHConfigHosts(),
	})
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
	writeJSON(w, http.StatusOK, nodes)
}

type nodePayload struct {
	ID          string            `json:"id"`
	Kind        model.NodeKind    `json:"kind"`
	WorkerURL   string            `json:"worker_url"`
	Token       string            `json:"token"`
	RotateToken bool              `json:"rotate_token"`
	SSHHost     string            `json:"ssh_host"`
	SSHUser     *string           `json:"ssh_user"`
	SSHPort     *int              `json:"ssh_port"`
	AuthMode    model.AuthMode    `json:"auth_mode"`
	Password    string            `json:"password"`
	WorkRoot    string            `json:"work_root"`
	DataDir     string            `json:"data_dir"`
	NvidiaSMI   string            `json:"nvidia_smi"`
	Priority    int               `json:"priority"`
	IsDefault   bool              `json:"is_default"`
	Enabled     *bool             `json:"enabled"`
	Tags        []string          `json:"tags"`
	Env         map[string]string `json:"env"`
	WorkerPort  int               `json:"worker_port"`
}

func (c *Controller) handleCreateNode(w http.ResponseWriter, r *http.Request) {
	var req nodePayload
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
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

	n := &model.Node{
		ID:          req.ID,
		Kind:        req.Kind,
		WorkerURL:   workerURL,
		SSHHost:     req.SSHHost,
		SSHUser:     sshUser,
		SSHPort:     sshPort,
		AuthMode:    req.AuthMode,
		PasswordEnc: req.Password,
		WorkRoot:    workRoot,
		DataDir:     dataDir,
		NvidiaSMI:   req.NvidiaSMI,
		Priority:    req.Priority,
		IsDefault:   req.IsDefault,
		Enabled:     enabled,
		Tags:        req.Tags,
		Env:         req.Env,
		Token:       token,
		WorkerPort:  req.WorkerPort,
		Status:      model.NodeStatusOffline,
	}
	if err := c.store.CreateNode(r.Context(), n); err != nil {
		writeErr(w, err)
		return
	}
	if n.IsDefault {
		_ = c.store.SetDefaultNode(r.Context(), n.ID)
	}
	c.events.Publish("node_updated", n)
	writeJSON(w, http.StatusCreated, n)
}

func (c *Controller) handleUpdateNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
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
	if req.Kind != "" {
		existing.Kind = req.Kind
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
	existing.Priority = req.Priority
	existing.IsDefault = req.IsDefault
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
	if req.IsDefault {
		_ = c.store.SetDefaultNode(r.Context(), existing.ID)
	}
	c.events.Publish("node_updated", existing)
	writeJSON(w, http.StatusOK, existing)
}

func (c *Controller) handleDeleteNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	c.transport.StopNode(id, true)
	if err := c.store.DeleteNode(r.Context(), id); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
}

func (c *Controller) handleStartNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	node, err := c.store.GetNode(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	node.Status = model.NodeStatusStarting
	_ = c.store.UpdateNode(r.Context(), node)
	c.events.Publish("node_updated", node)

	if _, err := c.transport.StartNode(r.Context(), node); err != nil {
		node.Status = model.NodeStatusError
		node.LastError = err.Error()
		_ = c.store.UpdateNode(r.Context(), node)
		c.events.Publish("node_updated", node)
		writeJSONError(w, http.StatusBadGateway, err.Error())
		return
	}
	node.Status = model.NodeStatusOnline
	node.LastError = ""
	node.LastSeenAt = model.NowUnix()
	_ = c.store.UpdateNode(r.Context(), node)
	c.events.Publish("node_updated", node)
	writeJSON(w, http.StatusOK, node)
}

func (c *Controller) handleStopNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	node, err := c.store.GetNode(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	c.transport.StopNode(id, true)
	node.Status = model.NodeStatusOffline
	_ = c.store.UpdateNode(r.Context(), node)
	c.events.Publish("node_updated", node)
	writeJSON(w, http.StatusOK, node)
}

func (c *Controller) handlePauseNode(paused bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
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
		c.events.Publish("node_updated", node)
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
	c.events.Publish("node_updated", node)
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
		det := gpu.NewDetector(req.NvidiaSMI, 0)
		gpus, _ := det.Detect(r.Context(), nil)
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
		health, err := client.Health(r.Context())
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
	jobs, err := c.store.ListJobs(r.Context(), store.JobFilter{BatchID: id})
	if err != nil {
		writeErr(w, err)
		return
	}
	if jobs == nil {
		jobs = []*model.Job{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"batch": batch,
		"jobs":  jobs,
	})
}

func (c *Controller) handleArchiveBatch(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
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
	for _, j := range jobs {
		if !j.Status.IsTerminal() {
			writeJSONError(w, http.StatusConflict, fmt.Sprintf("cannot archive batch %s while job %s is %s", id, j.Name, j.Status))
			return
		}
	}
	batch.Archived = true
	if err := c.store.UpdateBatch(r.Context(), batch); err != nil {
		writeErr(w, err)
		return
	}
	c.events.Publish("batch_updated", batch)
	writeJSON(w, http.StatusOK, batch)
}

func (c *Controller) handleUnarchiveBatch(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	batch, err := c.store.GetBatch(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	batch.Archived = false
	if err := c.store.UpdateBatch(r.Context(), batch); err != nil {
		writeErr(w, err)
		return
	}
	c.events.Publish("batch_updated", batch)
	writeJSON(w, http.StatusOK, batch)
}

func (c *Controller) handleBatchMetricsSummary(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := c.store.GetBatch(r.Context(), id); err != nil {
		writeErr(w, err)
		return
	}
	jobs, err := c.store.ListJobs(r.Context(), store.JobFilter{BatchID: id})
	if err != nil {
		writeErr(w, err)
		return
	}

	testColSet := make(map[string]bool)
	latestColSet := make(map[string]bool)
	rows := make([]model.JobMetricsSummaryRow, 0, len(jobs))

	for _, j := range jobs {
		metrics, err := c.store.ListJobMetrics(r.Context(), j.ID, 0)
		if err != nil {
			writeErr(w, err)
			return
		}
		testMetrics := make(map[string]float64)
		latestMetrics := make(map[string]float64)

		for _, m := range metrics {
			phase := strings.ToLower(strings.TrimSpace(m.Phase))
			if phase == "test" || phase == "summary" {
				for k, v := range m.Metrics {
					testMetrics[k] = v
					testColSet[k] = true
				}
			} else if phase == "" || phase == "train" || phase == "val" {
				for k, v := range m.Metrics {
					latestMetrics[k] = v
					latestColSet[k] = true
				}
			}
		}

		rows = append(rows, model.JobMetricsSummaryRow{
			JobID:         j.ID,
			JobName:       j.Name,
			Status:        j.Status,
			Node:          j.AssignedNode,
			TestMetrics:   testMetrics,
			LatestMetrics: latestMetrics,
		})
	}

	testCols := make([]string, 0, len(testColSet))
	for k := range testColSet {
		testCols = append(testCols, k)
	}
	sort.Strings(testCols)

	latestCols := make([]string, 0, len(latestColSet))
	for k := range latestColSet {
		latestCols = append(latestCols, k)
	}
	sort.Strings(latestCols)

	writeJSON(w, http.StatusOK, model.BatchMetricsSummary{
		BatchID:       id,
		TestColumns:   testCols,
		LatestColumns: latestCols,
		Rows:          rows,
	})
}

// --- Jobs & Batch Submit handlers ---

type createJobRequest struct {
	BatchID           string                   `json:"batch_id"`
	ProjectDir        string                   `json:"project_dir"`
	OnFailure         model.BatchFailurePolicy `json:"on_failure"`
	NotifyOn          model.NotifyPolicy       `json:"notify_on"`
	NotifierRef       string                   `json:"notifier_ref"`
	NotifyDebounceSec int                      `json:"notify_debounce_sec"`
	Name              string                   `json:"name"`
	Command           []string                 `json:"command"`
	WorkDir           string                   `json:"work_dir"`
	CleanWorkspace    bool                     `json:"clean_workspace"`
	Node              string                   `json:"node"`
	RequireTags       []string                 `json:"require_tags"`
	GPUs              *int                     `json:"gpus"`
	MinVRAMMB         int                      `json:"min_vram_mb"`
	MinDiskGB         int                      `json:"min_disk_gb"`
	CollectGlob       string                   `json:"collect_glob"`
	Env               map[string]string        `json:"env"`
	Priority          int                      `json:"priority"`
	MaxRetries        *int                     `json:"max_retries"`
	DependsOn         []string                 `json:"depends_on"`
}

func (c *Controller) handleCreateJob(w http.ResponseWriter, r *http.Request) {
	var req createJobRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(req.Command) == 0 {
		writeJSONError(w, http.StatusBadRequest, "command is required")
		return
	}
	if req.BatchID == "" {
		req.BatchID = "b-" + randomHex(4)
	}
	if req.Name == "" {
		req.Name = "job-" + randomHex(3)
	}

	settings := c.getSettings()
	// Ensure batch exists (create if not).
	if _, err := c.store.GetBatch(r.Context(), req.BatchID); errors.Is(err, model.ErrNotFound) {
		onFailure := req.OnFailure
		if onFailure == "" {
			onFailure = model.BatchFailurePolicy(settings.DefaultOnFailure)
		}
		notifyOn := req.NotifyOn
		if notifyOn == "" {
			notifyOn = model.NotifyPolicy(settings.DefaultNotifyOn)
		}
		debounce := req.NotifyDebounceSec
		if debounce == 0 {
			debounce = settings.DefaultNotifyDebounceSec
		}
		b := &model.Batch{
			ID:                req.BatchID,
			ProjectDir:        req.ProjectDir,
			OnFailure:         onFailure,
			NotifyOn:          notifyOn,
			NotifierRef:       req.NotifierRef,
			NotifyDebounceSec: debounce,
		}
		if err := c.store.CreateBatch(r.Context(), b); err != nil {
			writeErr(w, err)
			return
		}
	}

	gpus := 0
	if req.GPUs != nil {
		gpus = *req.GPUs
	}
	maxRetries := settings.DefaultMaxRetries
	if req.MaxRetries != nil {
		maxRetries = *req.MaxRetries
	}
	if gpus < 0 || maxRetries < 0 {
		writeJSONError(w, http.StatusBadRequest, "gpus and max_retries must be >= 0")
		return
	}

	job := &model.Job{
		ID:          "j-" + randomHex(6),
		BatchID:     req.BatchID,
		Name:        req.Name,
		Command:     req.Command,
		WorkDir:        req.WorkDir,
		CleanWorkspace: req.CleanWorkspace,
		NodeReq:        req.Node,
		RequireTags: req.RequireTags,
		GPUs:        gpus,
		MinVRAMMB:   req.MinVRAMMB,
		MinDiskGB:   req.MinDiskGB,
		CollectGlob: req.CollectGlob,
		Env:         req.Env,
		Priority:    req.Priority,
		MaxRetries:  maxRetries,
	}
	if err := c.store.CreateJob(r.Context(), job); err != nil {
		writeErr(w, err)
		return
	}
	for _, depRef := range req.DependsOn {
		depID := c.resolveDepID(r, req.BatchID, depRef)
		if err := c.store.AddJobDep(r.Context(), job.ID, depID); err != nil {
			_ = c.store.DeleteJob(r.Context(), job.ID)
			writeErr(w, err)
			return
		}
		job.DependsOn = append(job.DependsOn, depID)
	}

	c.events.Publish("job_updated", job)
	writeJSON(w, http.StatusCreated, job)
}

type submitBatchRequest struct {
	BatchID           string                   `json:"batch_id"`
	ProjectDir        string                   `json:"project_dir"`
	OnFailure         model.BatchFailurePolicy `json:"on_failure"`
	NotifyOn          model.NotifyPolicy       `json:"notify_on"`
	NotifierRef       string                   `json:"notifier_ref"`
	NotifyDebounceSec int                      `json:"notify_debounce_sec"`
	Jobs              []createJobRequest       `json:"jobs"`
}

func (c *Controller) handleSubmitBatch(w http.ResponseWriter, r *http.Request) {
	var req submitBatchRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(req.Jobs) == 0 {
		writeJSONError(w, http.StatusBadRequest, "jobs list is required")
		return
	}
	if req.BatchID == "" {
		req.BatchID = "b-" + randomHex(4)
	}

	settings := c.getSettings()
	if _, err := c.store.GetBatch(r.Context(), req.BatchID); errors.Is(err, model.ErrNotFound) {
		onFailure := req.OnFailure
		if onFailure == "" {
			onFailure = model.BatchFailurePolicy(settings.DefaultOnFailure)
		}
		notifyOn := req.NotifyOn
		if notifyOn == "" {
			notifyOn = model.NotifyPolicy(settings.DefaultNotifyOn)
		}
		debounce := req.NotifyDebounceSec
		if debounce == 0 {
			debounce = settings.DefaultNotifyDebounceSec
		}
		b := &model.Batch{
			ID:                req.BatchID,
			ProjectDir:        req.ProjectDir,
			OnFailure:         onFailure,
			NotifyOn:          notifyOn,
			NotifierRef:       req.NotifierRef,
			NotifyDebounceSec: debounce,
		}
		if err := c.store.CreateBatch(r.Context(), b); err != nil {
			writeErr(w, err)
			return
		}
	}

	created := make([]*model.Job, 0, len(req.Jobs))
	nameToID := make(map[string]string, len(req.Jobs))
	for _, jr := range req.Jobs {
		if jr.Name == "" {
			jr.Name = "job-" + randomHex(3)
		}
		gpus := 0
		if jr.GPUs != nil {
			gpus = *jr.GPUs
		}
		maxRetries := settings.DefaultMaxRetries
		if jr.MaxRetries != nil {
			maxRetries = *jr.MaxRetries
		}
		if gpus < 0 || maxRetries < 0 {
			writeJSONError(w, http.StatusBadRequest, "gpus and max_retries must be >= 0")
			return
		}
		workDir := jr.WorkDir
		if workDir == "" {
			workDir = req.ProjectDir
		}
		job := &model.Job{
			ID:          "j-" + randomHex(6),
			BatchID:     req.BatchID,
			Name:        jr.Name,
			Command:     jr.Command,
			WorkDir:        workDir,
			CleanWorkspace: jr.CleanWorkspace,
			NodeReq:        jr.Node,
			GPUs:        gpus,
			MinVRAMMB:   jr.MinVRAMMB,
			MinDiskGB:   jr.MinDiskGB,
			CollectGlob: jr.CollectGlob,
			Env:         jr.Env,
			Priority:    jr.Priority,
			MaxRetries:  maxRetries,
		}
		if err := c.store.CreateJob(r.Context(), job); err != nil {
			writeErr(w, err)
			return
		}
		created = append(created, job)
		nameToID[job.Name] = job.ID
	}

	for i, jr := range req.Jobs {
		for _, depRef := range jr.DependsOn {
			depID, ok := nameToID[depRef]
			if !ok {
				depID = c.resolveDepID(r, req.BatchID, depRef)
			}
			if err := c.store.AddJobDep(r.Context(), created[i].ID, depID); err != nil {
				writeErr(w, err)
				return
			}
			created[i].DependsOn = append(created[i].DependsOn, depID)
		}
		c.events.Publish("job_updated", created[i])
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"batch_id": req.BatchID,
		"jobs":     created,
	})
}

func (c *Controller) resolveDepID(r *http.Request, batchID, ref string) string {
	if j, err := c.store.GetJobByBatchAndName(r.Context(), batchID, ref); err == nil {
		return j.ID
	}
	return ref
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
	writeJSON(w, http.StatusOK, jobs)
}

func (c *Controller) handleGetJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	job, err := c.store.GetJob(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (c *Controller) handleCancelJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	job, err := c.store.GetJob(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	if job.Status.IsTerminal() {
		writeJSON(w, http.StatusOK, job)
		return
	}
	if job.Status == model.JobStatusQueued || job.Status == model.JobStatusSyncing {
		if job.AssignedNode != "" && job.ExecutionID != "" {
			if client, ok := c.transport.Client(job.AssignedNode); ok {
				_ = client.Cancel(r.Context(), job.ExecutionID)
			}
		}
		job.Status = model.JobStatusCancelled
		job.FinishedAt = model.NowUnix()
		_ = c.store.UpdateJob(r.Context(), job)
		c.events.Publish("job_updated", job)
		c.handleJobTerminal(r.Context(), job)
		writeJSON(w, http.StatusOK, job)
		return
	}
	if job.AssignedNode != "" && job.ExecutionID != "" {
		if client, ok := c.transport.Client(job.AssignedNode); ok {
			if err := client.Cancel(r.Context(), job.ExecutionID); err != nil {
				writeJSONError(w, http.StatusBadGateway, err.Error())
				return
			}
		}
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "cancelling", "job_id": job.ID})
}

func (c *Controller) handleRetryJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	job, err := c.store.GetJob(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	if !job.Status.IsTerminal() {
		writeJSONError(w, http.StatusConflict, fmt.Sprintf("cannot retry job in status %q", job.Status))
		return
	}
	job.Status = model.JobStatusQueued
	job.AssignedNode = ""
	job.AssignedGPUs = nil
	job.ExecutionID = ""
	job.ExitCode = nil
	job.FailureReason = ""
	job.StartedAt = 0
	job.FinishedAt = 0
	if err := c.store.UpdateJob(r.Context(), job); err != nil {
		writeErr(w, err)
		return
	}
	c.events.Publish("job_updated", job)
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
	job, err := c.store.GetJob(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	job.Priority = body.Priority
	if err := c.store.UpdateJob(r.Context(), job); err != nil {
		writeErr(w, err)
		return
	}
	c.events.Publish("job_updated", job)
	writeJSON(w, http.StatusOK, job)
}

func (c *Controller) handleReorderJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req model.WorkerReorderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	job, err := c.store.GetJob(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	if job.Status != model.JobStatusQueued {
		writeJSONError(w, http.StatusConflict, "only queued jobs can be reordered")
		return
	}

	// If already dispatched to a Worker's internal queue, forward reorder directly.
	if job.AssignedNode != "" && job.ExecutionID != "" {
		client, ok := c.transport.Client(job.AssignedNode)
		if !ok {
			writeJSONError(w, http.StatusBadGateway, "worker client is not connected")
			return
		}
		resp, err := client.ReorderQueue(r.Context(), job.ExecutionID, req)
		if err != nil {
			writeJSONError(w, http.StatusBadGateway, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"job_id":         job.ID,
			"execution_id":   resp.ExecutionID,
			"queue_position": resp.QueuePosition,
		})
		return
	}

	// Otherwise adjust priority within the Controller's queued jobs.
	queued, err := c.store.ListJobs(r.Context(), store.JobFilter{Status: model.JobStatusQueued})
	if err != nil {
		writeErr(w, err)
		return
	}
	pending := make([]*model.Job, 0, len(queued))
	curIdx := -1
	for _, q := range queued {
		if q.ExecutionID != "" {
			continue
		}
		if q.ID == job.ID {
			curIdx = len(pending)
			continue
		}
		pending = append(pending, q)
	}
	if curIdx < 0 {
		curIdx = len(pending)
	}

	var pos int
	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "front":
		pos = 0
	case "back":
		pos = len(pending)
	case "up":
		pos = curIdx - 1
	case "down":
		pos = curIdx + 1
	case "position":
		pos = req.Position
	default:
		writeJSONError(w, http.StatusBadRequest, "action must be one of: front, back, up, down, position")
		return
	}
	if pos < 0 {
		pos = 0
	}
	if pos > len(pending) {
		pos = len(pending)
	}

	ordered := make([]*model.Job, 0, len(pending)+1)
	ordered = append(ordered, pending[:pos]...)
	ordered = append(ordered, job)
	ordered = append(ordered, pending[pos:]...)

	for idx, item := range ordered {
		wantPriority := (len(ordered) - idx) * 10
		if item.Priority != wantPriority {
			item.Priority = wantPriority
			if err := c.store.UpdateJob(r.Context(), item); err != nil {
				writeErr(w, err)
				return
			}
			c.events.Publish("job_updated", item)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"job_id":         job.ID,
		"priority":       job.Priority,
		"queue_position": pos,
	})
}

func (c *Controller) handleJobLogs(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	job, err := c.store.GetJob(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	offset, _ := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	follow := r.URL.Query().Get("follow") == "1"

	client, hasClient := c.transport.Client(job.AssignedNode)
	if !follow {
		if hasClient && job.ExecutionID != "" {
			if logs, err := client.Logs(r.Context(), job.ExecutionID, offset, 65536); err == nil {
				writeJSON(w, http.StatusOK, logs)
				return
			}
		}
		if logs, ok := c.readLocalJobLogs(job, offset, 65536); ok {
			writeJSON(w, http.StatusOK, logs)
			return
		}
		writeJSON(w, http.StatusOK, model.WorkerLogsResponse{Data: "", NextOffset: offset, EOF: job.Status.IsTerminal()})
		return
	}

	// SSE follow mode
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSONError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	if !hasClient || job.ExecutionID == "" {
		c.emitLocalLogsSSE(w, flusher, job, offset)
		return
	}

	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()

	for {
		logs, err := client.Logs(r.Context(), job.ExecutionID, offset, 65536)
		if err != nil {
			c.emitLocalLogsSSE(w, flusher, job, offset)
			return
		}
		if logs != nil {
			if logs.Data != "" {
				b, _ := json.Marshal(logs)
				_, _ = fmt.Fprintf(w, "event: log\ndata: %s\n\n", b)
				flusher.Flush()
			}
			offset = logs.NextOffset
			if logs.EOF {
				_, _ = fmt.Fprintf(w, "event: eof\ndata: {}\n\n")
				flusher.Flush()
				return
			}
		}
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
		}
	}
}

func (c *Controller) emitLocalLogsSSE(w http.ResponseWriter, flusher http.Flusher, job *model.Job, offset int64) {
	if logs, ok := c.readLocalJobLogs(job, offset, 65536); ok && logs.Data != "" {
		b, _ := json.Marshal(logs)
		_, _ = fmt.Fprintf(w, "event: log\ndata: %s\n\n", b)
		flusher.Flush()
	}
	_, _ = fmt.Fprintf(w, "event: eof\ndata: {}\n\n")
	flusher.Flush()
}

func (c *Controller) readLocalJobLogs(job *model.Job, offset, limit int64) (*model.WorkerLogsResponse, bool) {
	candidates := []string{
		filepath.Join(c.cfg.DataDir, "logs", job.ID+".log"),
	}
	if job.OutputDir != "" {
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
		size := st.Size()
		off := offset
		if off < 0 {
			off = 0
		}
		if off > size {
			off = size
		}
		_, _ = f.Seek(off, io.SeekStart)
		buf := make([]byte, limit)
		n, _ := io.ReadFull(f, buf)
		_ = f.Close()
		nextOff := off + int64(n)
		return &model.WorkerLogsResponse{
			Data:       string(buf[:n]),
			NextOffset: nextOff,
			EOF:        job.Status.IsTerminal() && nextOff >= size,
		}, true
	}
	return nil, false
}

func (c *Controller) handleJobMetrics(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	afterID, _ := strconv.ParseInt(r.URL.Query().Get("after_id"), 10, 64)
	metrics, err := c.store.ListJobMetrics(r.Context(), id, afterID)
	if err != nil {
		writeErr(w, err)
		return
	}
	if metrics == nil {
		metrics = []*model.JobMetric{}
	}
	writeJSON(w, http.StatusOK, metrics)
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
			w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filepath.Base(strings.TrimSpace(relPath))))
			if _, err := client.DownloadFile(r.Context(), job.ExecutionID, relPath, w); err == nil {
				return
			}
			w.Header().Del("Content-Disposition")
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
	if err := json.NewDecoder(r.Body).Decode(&n); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := c.store.UpsertNotifier(r.Context(), &n); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, n)
}

func (c *Controller) handleDeleteNotifier(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := c.store.DeleteNotifier(r.Context(), name); err != nil {
		writeErr(w, err)
		return
	}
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
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}
	batchID := r.URL.Query().Get("batch_id")
	logs, err := c.store.ListNotificationLogs(r.Context(), batchID, limit)
	if err != nil {
		writeErr(w, err)
		return
	}
	if logs == nil {
		logs = []*model.NotificationLog{}
	}
	writeJSON(w, http.StatusOK, logs)
}

func (c *Controller) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, c.getSettings())
}

func (c *Controller) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	cur := c.getSettings()
	var req struct {
		UsageSampleIntervalSec   *int    `json:"usage_sample_interval_sec"`
		UsageRetentionHours      *int    `json:"usage_retention_hours"`
		DefaultMaxRetries        *int    `json:"default_max_retries"`
		DefaultOnFailure         *string `json:"default_on_failure"`
		DefaultNotifyOn          *string `json:"default_notify_on"`
		DefaultNotifyDebounceSec *int    `json:"default_notify_debounce_sec"`
		CancelGraceSeconds       *int    `json:"cancel_grace_seconds"`
		ExternalGPUBusyMB        *int    `json:"external_gpu_busy_mb"`
		ArtifactMaxMB            *int    `json:"artifact_max_mb"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.UsageSampleIntervalSec != nil {
		if *req.UsageSampleIntervalSec < 5 || *req.UsageSampleIntervalSec > 300 {
			writeJSONError(w, http.StatusBadRequest, "usage_sample_interval_sec must be between 5 and 300")
			return
		}
		cur.UsageSampleIntervalSec = *req.UsageSampleIntervalSec
	}
	if req.UsageRetentionHours != nil {
		if *req.UsageRetentionHours < 1 || *req.UsageRetentionHours > 720 {
			writeJSONError(w, http.StatusBadRequest, "usage_retention_hours must be between 1 and 720")
			return
		}
		cur.UsageRetentionHours = *req.UsageRetentionHours
	}
	if req.DefaultMaxRetries != nil {
		if *req.DefaultMaxRetries < 0 || *req.DefaultMaxRetries > 10 {
			writeJSONError(w, http.StatusBadRequest, "default_max_retries must be between 0 and 10")
			return
		}
		cur.DefaultMaxRetries = *req.DefaultMaxRetries
	}
	if req.DefaultOnFailure != nil {
		if !isValidOnFailure(*req.DefaultOnFailure) {
			writeJSONError(w, http.StatusBadRequest, "default_on_failure must be 'continue' or 'stop_batch'")
			return
		}
		cur.DefaultOnFailure = *req.DefaultOnFailure
	}
	if req.DefaultNotifyOn != nil {
		if !isValidNotifyOn(*req.DefaultNotifyOn) {
			writeJSONError(w, http.StatusBadRequest, "default_notify_on must be smart, batch_only, every_job, failure_only, or none")
			return
		}
		cur.DefaultNotifyOn = *req.DefaultNotifyOn
	}
	if req.DefaultNotifyDebounceSec != nil {
		if *req.DefaultNotifyDebounceSec < 0 || *req.DefaultNotifyDebounceSec > 600 {
			writeJSONError(w, http.StatusBadRequest, "default_notify_debounce_sec must be between 0 and 600")
			return
		}
		cur.DefaultNotifyDebounceSec = *req.DefaultNotifyDebounceSec
	}
	if req.CancelGraceSeconds != nil {
		if *req.CancelGraceSeconds < 1 || *req.CancelGraceSeconds > 120 {
			writeJSONError(w, http.StatusBadRequest, "cancel_grace_seconds must be between 1 and 120")
			return
		}
		cur.CancelGraceSeconds = *req.CancelGraceSeconds
	}
	if req.ExternalGPUBusyMB != nil {
		if *req.ExternalGPUBusyMB < 0 || *req.ExternalGPUBusyMB > 65536 {
			writeJSONError(w, http.StatusBadRequest, "external_gpu_busy_mb must be between 0 and 65536")
			return
		}
		cur.ExternalGPUBusyMB = *req.ExternalGPUBusyMB
	}
	if req.ArtifactMaxMB != nil {
		if *req.ArtifactMaxMB < 1 || *req.ArtifactMaxMB > 2048 {
			writeJSONError(w, http.StatusBadRequest, "artifact_max_mb must be between 1 and 2048")
			return
		}
		cur.ArtifactMaxMB = *req.ArtifactMaxMB
	}

	if err := c.store.SetSettings(r.Context(), map[string]string{
		"usage_sample_interval_sec":   strconv.Itoa(cur.UsageSampleIntervalSec),
		"usage_retention_hours":       strconv.Itoa(cur.UsageRetentionHours),
		"default_max_retries":         strconv.Itoa(cur.DefaultMaxRetries),
		"default_on_failure":          cur.DefaultOnFailure,
		"default_notify_on":           cur.DefaultNotifyOn,
		"default_notify_debounce_sec": strconv.Itoa(cur.DefaultNotifyDebounceSec),
		"cancel_grace_seconds":        strconv.Itoa(cur.CancelGraceSeconds),
		"external_gpu_busy_mb":        strconv.Itoa(cur.ExternalGPUBusyMB),
		"artifact_max_mb":             strconv.Itoa(cur.ArtifactMaxMB),
	}); err != nil {
		writeErr(w, err)
		return
	}

	c.mu.Lock()
	c.settings = cur
	c.mu.Unlock()
	writeJSON(w, http.StatusOK, cur)
}

// --- Global SSE handler ---

func (c *Controller) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSONError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	flusher.Flush()

	ch, unsub := c.events.Subscribe()
	defer unsub()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			b, err := formatSSE(ev)
			if err != nil {
				continue
			}
			_, _ = io.Writer(w).Write(b)
			flusher.Flush()
		}
	}
}

func writeErr(w http.ResponseWriter, err error) {
	switch {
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
