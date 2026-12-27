package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/gpu"
	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/safefs"
	"github.com/ZiyuZ/Tarmac/internal/transport"
)

func (c *Controller) handleListSSHHosts(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"hosts": transport.ListSSHConfigHosts()})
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
	DiskGuardMinFreeGB *int `json:"disk_guard_min_free_gb"`

	ExtraDiskPaths []string          `json:"extra_disk_paths"`
	ID             string            `json:"id"`
	Kind           model.NodeKind    `json:"kind"`
	WorkerURL      string            `json:"worker_url"`
	Token          string            `json:"token"`
	RotateToken    bool              `json:"rotate_token"`
	SSHHost        string            `json:"ssh_host"`
	SSHUser        *string           `json:"ssh_user"`
	SSHPort        *int              `json:"ssh_port"`
	Password       string            `json:"password"` // One-time Direct Worker enrollment password (never persisted).
	WorkRoot       string            `json:"work_root"`
	ResourceRoot   *string           `json:"resource_root"`
	DataDir        string            `json:"data_dir"`
	NvidiaSMI      string            `json:"nvidia_smi"`
	Priority       *int              `json:"priority"`
	IsDefault      *bool             `json:"is_default"`
	Enabled        *bool             `json:"enabled"`
	Tags           []string          `json:"tags"`
	Env            map[string]string `json:"env"`
	WorkerPort     int               `json:"worker_port"`
}

func (c *Controller) applyNodePayload(ctx context.Context, n *model.Node, req nodePayload, isCreate bool) (int, error) {
	if req.Kind != "" {
		n.Kind = req.Kind
	}
	var err error
	n.ResourceRoot, err = resourceRoot(n.Kind, n.ResourceRoot, req.ResourceRoot)
	if err != nil {
		return 0, err
	}
	if req.WorkerURL != "" {
		n.WorkerURL = transport.NormalizeWorkerURL(req.WorkerURL)
	}
	if req.SSHHost != "" {
		n.SSHHost = req.SSHHost
	}
	if req.SSHUser != nil {
		n.SSHUser = *req.SSHUser
	}
	if req.SSHPort != nil {
		n.SSHPort = *req.SSHPort
	}
	if req.WorkRoot != "" {
		n.WorkRoot = req.WorkRoot
	}
	if req.DataDir != "" {
		n.DataDir = req.DataDir
	}
	if req.NvidiaSMI != "" {
		n.NvidiaSMI = req.NvidiaSMI
	}
	if req.Priority != nil {
		n.Priority = *req.Priority
	}
	if req.IsDefault != nil {
		n.IsDefault = *req.IsDefault
	}
	if req.Enabled != nil {
		n.Enabled = *req.Enabled
	}
	if v := req.DiskGuardMinFreeGB; v != nil {
		if *v != 0 {
			if err := (model.DiskGuard{MinFreeGB: *v}).Validate(); err != nil {
				return http.StatusBadRequest, err
			}
		}
		n.DiskGuardMinFreeGB = *v
	}
	if req.ExtraDiskPaths != nil {
		if err := model.ValidateDiskPaths(req.ExtraDiskPaths); err != nil {
			return http.StatusBadRequest, err
		}
		n.ExtraDiskPaths = req.ExtraDiskPaths
	}
	if req.Tags != nil {
		n.Tags = req.Tags
	}
	if req.Env != nil {
		n.Env = req.Env
	}
	if req.WorkerPort > 0 {
		n.WorkerPort = req.WorkerPort
	}

	if n.Kind == model.NodeKindDirect {
		if n.WorkerURL == "" {
			return http.StatusBadRequest, fmt.Errorf("worker_url is required for direct node")
		}
		if n.WorkRoot == "" {
			n.WorkRoot = "workspaces"
		}
		if n.DataDir == "" {
			n.DataDir = "data"
		}
		switch {
		case strings.TrimSpace(req.Token) != "":
			n.Token = strings.TrimSpace(req.Token)
		case req.Password != "":
			enrolled, err := transport.EnrollDirectWorker(ctx, n.WorkerURL, req.Password, c.controllerClientID(ctx), req.RotateToken)
			if err != nil {
				return http.StatusBadGateway, fmt.Errorf("enroll direct worker: %w", err)
			}
			n.Token = enrolled.Token
		case isCreate:
			return http.StatusBadRequest, fmt.Errorf("token or password is required for direct node")
		}
	}
	return 0, nil
}

func (c *Controller) handleCreateNode(w http.ResponseWriter, r *http.Request) {
	var req nodePayload
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	n := &model.Node{
		ID:      req.ID,
		Enabled: true,
		Token:   randomHex(16),
		Status:  model.NodeStatusOffline,
	}
	if code, err := c.applyNodePayload(r.Context(), n, req, true); err != nil {
		if code != 0 {
			writeJSONError(w, code, err.Error())
		} else {
			writeErr(w, err)
		}
		return
	}
	nc := c.connection(n.ID)
	nc.Lock()
	defer nc.Unlock()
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
	if code, err := c.applyNodePayload(r.Context(), existing, req, false); err != nil {
		if code != 0 {
			writeJSONError(w, code, err.Error())
		} else {
			writeErr(w, err)
		}
		return
	}
	if err := c.updateNodeIntent(r.Context(), nc, existing); err != nil {
		writeErr(w, err)
		return
	}
	if req.IsDefault != nil && *req.IsDefault {
		_ = c.store.SetDefaultNode(r.Context(), existing.ID)
	}
	if existing.Kind != prevKind || existing.ResourceRoot != prevResourceRoot ||
		existing.DataDir != prevDataDir || existing.WorkerURL != prevWorkerURL || existing.SSHHost != prevSSHHost {
		c.invalidateStorage(id)
	}
	c.publishNode(existing)
	writeJSON(w, http.StatusOK, existing)
}

func (c *Controller) updateNodeIntent(ctx context.Context, nc *nodeConnection, node *model.Node) error {
	c.queueMu.Lock()
	defer c.queueMu.Unlock()
	if err := c.store.UpdateNode(ctx, node); err != nil {
		return err
	}
	nc.revision++
	c.queueRevision++
	return nil
}

func (c *Controller) assignedJobIDs(ctx context.Context, id string) ([]string, error) {
	assigned, err := c.store.ListAssignedExecutions(ctx, id)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(assigned))
	for i, ex := range assigned {
		ids[i] = ex.JobID
	}
	return ids, nil
}

func (c *Controller) handleDeleteNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	nc := c.connection(id)
	reject := func(ids []string, err error) {
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":   "Finish or cancel assigned jobs before deleting this node: " + strings.Join(ids, ", "),
			"job_ids": ids,
		})
	}
	if !nc.TryLock() {
		if ids, err := c.assignedJobIDs(r.Context(), id); err != nil || len(ids) > 0 {
			reject(ids, err)
			return
		}
		nc.interrupt()
		nc.Lock()
	}
	defer nc.Unlock()
	c.queueMu.Lock()
	ids, err := c.assignedJobIDs(r.Context(), id)
	if err == nil && len(ids) == 0 {
		err = c.store.DeleteNode(r.Context(), id)
		if err == nil {
			c.queueRevision++
		}
	}
	c.queueMu.Unlock()
	if err != nil || len(ids) > 0 {
		reject(ids, err)
		return
	}
	nc.reset()
	c.transport.StopNode(id, true)
	c.clearNodeStatus(id, nc)
	c.invalidateStorage(id)
	c.events.Publish("node_deleted", map[string]string{"id": id})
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
	if err := c.updateNodeIntent(r.Context(), nc, node); err != nil {
		writeErr(w, err)
		return
	}
	nc.reset()
	c.transport.StopNode(id, true)
	c.clearNodeStatus(id, nc)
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
		if err := c.updateNodeIntent(r.Context(), nc, node); err != nil {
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
	hours = min(max(hours, 1), 24)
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

type nodeTestResult struct {
	OK          bool    `json:"ok"`
	Arch        string  `json:"arch,omitempty"`
	GPUCount    int     `json:"gpu_count"`
	DiskFreeGB  float64 `json:"disk_free_gb"`
	LatencyMS   int64   `json:"latency_ms"`
	ResolvedSSH string  `json:"resolved_ssh,omitempty"`
	Error       string  `json:"error,omitempty"`
}

func (c *Controller) handleTestNode(w http.ResponseWriter, r *http.Request) {
	var req nodePayload
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	start := time.Now()
	var res nodeTestResult
	switch {
	case req.Kind == "" || req.Kind == model.NodeKindLocal:
		res = c.testLocalNode(r.Context(), req)
	case req.Kind == model.NodeKindDirect:
		res = c.testDirectNode(r.Context(), req)
	default:
		res = c.testSSHNode(r.Context(), req)
	}
	res.LatencyMS = time.Since(start).Milliseconds()
	writeJSON(w, http.StatusOK, res)
}

func (c *Controller) testLocalNode(ctx context.Context, req nodePayload) nodeTestResult {
	det := gpu.NewDetector(req.NvidiaSMI)
	gpus, _ := det.Detect(ctx)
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
	diskFree, _ := safefs.DiskFreeGB(probe)
	return nodeTestResult{
		OK:         true,
		Arch:       runtime.GOARCH,
		GPUCount:   len(gpus),
		DiskFreeGB: diskFree,
	}
}

func (c *Controller) testDirectNode(ctx context.Context, req nodePayload) nodeTestResult {
	workerURL := transport.NormalizeWorkerURL(req.WorkerURL)
	if workerURL == "" {
		return nodeTestResult{Error: "worker_url is required"}
	}
	tok := strings.TrimSpace(req.Token)
	if tok == "" && req.ID != "" {
		if existing, err := c.store.GetNode(ctx, req.ID); err == nil && existing.Kind == model.NodeKindDirect {
			tok = existing.Token
		}
	}
	if tok == "" && req.Password != "" {
		enrolled, err := transport.EnrollDirectWorker(ctx, workerURL, req.Password, c.controllerClientID(ctx), false)
		if err != nil {
			return nodeTestResult{Error: err.Error()}
		}
		tok = enrolled.Token
	}
	if tok == "" {
		return nodeTestResult{Error: "token or password is required"}
	}
	client := transport.NewHTTPWorkerClient(workerURL, tok, nil)
	health, err := c.transport.CheckHealth(ctx, client)
	if err != nil {
		return nodeTestResult{Error: err.Error()}
	}
	status, err := client.Status(ctx, nil)
	if err != nil {
		return nodeTestResult{Error: err.Error()}
	}
	return nodeTestResult{
		OK:         true,
		Arch:       health.Arch,
		GPUCount:   len(status.GPUs),
		DiskFreeGB: status.DiskFreeGB,
	}
}

func (c *Controller) testSSHNode(ctx context.Context, req nodePayload) nodeTestResult {
	var user string
	if req.SSHUser != nil {
		user = *req.SSHUser
	}
	var port int
	if req.SSHPort != nil {
		port = *req.SSHPort
	}
	res, err := transport.ProbeSSHNode(ctx, req.SSHHost, user, port, req.NvidiaSMI, req.WorkRoot, req.DataDir)
	if err != nil {
		return nodeTestResult{ResolvedSSH: res.ResolvedSSH, Error: err.Error()}
	}
	return nodeTestResult{
		OK:          true,
		Arch:        res.Arch,
		GPUCount:    res.GPUCount,
		DiskFreeGB:  res.DiskFreeGB,
		ResolvedSSH: res.ResolvedSSH,
	}
}
