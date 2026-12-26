package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/gpu"
	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/transport"
)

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
	if err := c.updateNodeIntent(r.Context(), nc, existing); err != nil {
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

// The caller holds nc. Invalidate placements that were computed before
// this edit, including any transfer still running on this particular node.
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
		// A rejected delete must not abort a reconnect needed by an active job.
		if ids, err := c.assignedJobIDs(r.Context(), id); err != nil || len(ids) > 0 {
			reject(ids, err)
			return
		}
		nc.interrupt()
		nc.Lock()
	}
	defer nc.Unlock()
	// reserveJob uses the same lock. Recheck after waiting for a connection.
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
	c.storage.invalidate(id)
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
	return nodeTestResult{
		OK:         true,
		Arch:       runtime.GOARCH,
		GPUCount:   len(gpus),
		DiskFreeGB: diskFreeGB(probe),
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
	status, err := client.Status(ctx)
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
	if req.SSHHost == "" {
		return nodeTestResult{Error: "ssh_host is required"}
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

	probeCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	resolvedSSH := transport.ResolveSSHConfig(probeCtx, req.SSHHost, sshUser, sshPort)
	cmd := exec.CommandContext(probeCtx, "ssh", args...)
	if req.AuthMode == model.AuthModePassword && req.Password != "" {
		selfBin, _ := os.Executable()
		if extraEnv, cfn, err := transport.PrepareAskpassEnv(selfBin, req.Password); err == nil {
			cmd.Env = append(os.Environ(), extraEnv...)
			defer cfn()
		}
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg == "" {
			errMsg = err.Error()
		}
		return nodeTestResult{ResolvedSSH: resolvedSSH, Error: errMsg}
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
		dfStr := strings.TrimSuffix(strings.TrimSpace(parts[2]), "G")
		diskFree, _ = strconv.ParseFloat(strings.TrimSpace(dfStr), 64)
	}
	return nodeTestResult{
		OK:          true,
		Arch:        arch,
		GPUCount:    gpuCount,
		DiskFreeGB:  diskFree,
		ResolvedSSH: resolvedSSH,
	}
}
