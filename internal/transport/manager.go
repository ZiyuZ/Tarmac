package transport

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/safefs"
)

// LocalLauncher starts an in-process or subprocess local worker and returns a stop func and bound URL.
type LocalLauncher func(ctx context.Context, node *model.Node) (baseURL string, stop func() error, err error)

// ManagerConfig configures the Worker transport Manager.
type ManagerConfig struct {
	Version       string
	SelfBinary    string
	BinaryCache   string // Optional directory containing tarmac-linux-<arch> binaries for cross-arch SSH deploy.
	LocalLauncher LocalLauncher
}

type managedNode struct {
	draining  bool
	node      *model.Node
	client    WorkerClient
	cancel    context.CancelFunc
	stopLocal func() error
}

// Manager manages local workers, SSH deployment, and SSH port-forwarding tunnels.
type Manager struct {
	cfg ManagerConfig

	mu    sync.RWMutex
	nodes map[string]*managedNode
}

func NewManager(cfg ManagerConfig) *Manager {
	if cfg.Version == "" {
		cfg.Version = "dev"
	}
	if cfg.SelfBinary == "" {
		if exe, err := os.Executable(); err == nil {
			cfg.SelfBinary = exe
		}
	}
	return &Manager{
		cfg:   cfg,
		nodes: make(map[string]*managedNode),
	}
}

func (m *Manager) Client(nodeID string) (WorkerClient, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	mn, ok := m.nodes[nodeID]
	if !ok {
		return nil, false
	}
	return mn.client, true
}

func (m *Manager) Draining(id string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	node := m.nodes[id]
	return node != nil && node.draining
}

func (m *Manager) RegisterDirect(node *model.Node, client WorkerClient) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if prev, ok := m.nodes[node.ID]; ok && prev.cancel != nil {
		prev.cancel()
	}
	m.nodes[node.ID] = &managedNode{
		node:   node,
		client: client,
	}
}

func (m *Manager) StartNode(ctx context.Context, node *model.Node) (WorkerClient, error) {
	if node == nil || node.ID == "" {
		return nil, fmt.Errorf("%w: node is required", model.ErrInvalidInput)
	}
	if existing, ok := m.Client(node.ID); ok {
		if _, err := m.CheckHealth(ctx, existing); err == nil {
			return existing, nil
		}
		m.StopNode(node.ID, false)
	}

	switch node.Kind {
	case model.NodeKindLocal:
		return m.startLocalNode(ctx, node)
	case model.NodeKindSSH:
		return m.startSSHNode(ctx, node)
	case model.NodeKindDirect:
		return m.startDirectNode(ctx, node)
	default:
		return nil, fmt.Errorf("%w: unsupported node kind %q", model.ErrInvalidInput, node.Kind)
	}
}

func (m *Manager) startDirectNode(ctx context.Context, node *model.Node) (WorkerClient, error) {
	baseURL := NormalizeWorkerURL(node.WorkerURL)
	if baseURL == "" {
		return nil, fmt.Errorf("%w: worker_url is required for direct node", model.ErrInvalidInput)
	}
	if node.Token == "" {
		return nil, fmt.Errorf("%w: token is required for direct node", model.ErrInvalidInput)
	}
	client := NewHTTPWorkerClient(baseURL, node.Token, nil)
	if _, err := m.CheckHealth(ctx, client); err != nil {
		return nil, fmt.Errorf("direct worker health check failed: %w", err)
	}
	m.RegisterDirect(node, client)
	return client, nil
}

func (m *Manager) StopNode(nodeID string, stopLocal bool) {
	m.mu.Lock()
	mn, ok := m.nodes[nodeID]
	if ok {
		delete(m.nodes, nodeID)
	}
	m.mu.Unlock()
	if !ok {
		return
	}
	if mn.cancel != nil {
		mn.cancel()
	}
	if stopLocal && mn.stopLocal != nil {
		_ = mn.stopLocal()
	}
}

func (m *Manager) DetachAll() {
	m.mu.Lock()
	all := make([]*managedNode, 0, len(m.nodes))
	for _, mn := range m.nodes {
		all = append(all, mn)
	}
	m.nodes = make(map[string]*managedNode)
	m.mu.Unlock()
	for _, mn := range all {
		if mn.cancel != nil {
			mn.cancel()
		}
	}
}

func (m *Manager) startLocalNode(ctx context.Context, node *model.Node) (WorkerClient, error) {
	var baseURL string
	var stopFn func() error
	var err error

	if m.cfg.LocalLauncher != nil {
		baseURL, stopFn, err = m.cfg.LocalLauncher(ctx, node)
		if err != nil {
			return nil, err
		}
	} else {
		port := node.WorkerPort
		if port == 0 {
			port, err = pickFreePort()
			if err != nil {
				return nil, err
			}
			node.WorkerPort = port
		}
		addr := fmt.Sprintf("127.0.0.1:%d", port)
		if conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp", addr); err == nil {
			conn.Close()
			client := NewHTTPWorkerClient("http://"+addr, node.Token, nil)
			h, err := client.Health(ctx)
			if err != nil {
				return nil, fmt.Errorf("existing local worker: %w", err)
			}
			mn := &managedNode{node: node, client: client}
			replaced := false
			if runtime.GOOS == "linux" && h.Version == m.cfg.Version && h.PID > 1 {
				current, currentErr := os.Stat(m.cfg.SelfBinary)
				live, liveErr := os.Stat(fmt.Sprintf("/proc/%d/exe", h.PID))
				replaced = currentErr == nil && liveErr == nil && !os.SameFile(current, live)
			}
			replace, err := m.inspectManagedWorker(mn, h, replaced)
			if err != nil {
				return nil, err
			}
			if !replace {
				mn.stopLocal = func() error {
					stopCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					defer cancel()
					return stopManagedWorker(stopCtx, client, true)
				}
				m.mu.Lock()
				m.nodes[node.ID] = mn
				m.mu.Unlock()
				return client, nil
			}
			if err := m.replaceWorker(ctx, mn, h); err != nil {
				return nil, err
			}
		}
		args := []string{
			"worker",
			"--listen", addr,
			"--token", node.Token,
			"--data-dir", node.DataDir,
		}
		if node.WorkRoot != "" {
			args = append(args, "--disk-path", node.WorkRoot)
		}
		if node.NvidiaSMI != "" {
			args = append(args, "--nvidia-smi", node.NvidiaSMI)
		}
		cmd := exec.Command(m.cfg.SelfBinary, args...)
		setProcessGroup(cmd)
		if err := cmd.Start(); err != nil {
			return nil, fmt.Errorf("start local worker: %w", err)
		}
		go func() { _ = cmd.Wait() }()
		baseURL = "http://" + addr
		stopFn = func() error {
			stopProcessGroup(cmd)
			return nil
		}
	}

	client := NewHTTPWorkerClient(baseURL, node.Token, nil)
	if err := m.waitHealth(ctx, client, 5*time.Second); err != nil {
		if stopFn != nil {
			_ = stopFn()
		}
		return nil, err
	}

	m.mu.Lock()
	m.nodes[node.ID] = &managedNode{
		node:      node,
		client:    client,
		stopLocal: stopFn,
	}
	m.mu.Unlock()
	return client, nil
}

func (m *Manager) startSSHNode(ctx context.Context, node *model.Node) (WorkerClient, error) {
	if node.SSHHost == "" {
		return nil, fmt.Errorf("%w: ssh_host is required", model.ErrInvalidInput)
	}
	remotePort := node.WorkerPort
	if remotePort == 0 {
		remotePort = 7701
		node.WorkerPort = remotePort
	}

	remoteDir := "~/.local/share/tarmac"
	remoteBin := remoteDir + "/tarmac"
	probe := fmt.Sprintf(
		`mkdir -p %s && uname -m && awk '$2 ~ /:%04X$/ && $4 == "0A" {found=1} END {print found ? "listening" : "free"}' /proc/net/tcp && (sha256sum %s 2>/dev/null || shasum -a 256 %s 2>/dev/null || echo "")`,
		remoteDir, remotePort, remoteBin, remoteBin,
	)
	output, err := m.runSSHCommand(ctx, node, probe)
	if err != nil {
		return nil, fmt.Errorf("probe remote worker: %w", err)
	}
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if len(lines) < 2 {
		return nil, errors.New("could not determine remote worker state")
	}
	remoteArch := normalizeArch(strings.TrimSpace(lines[0]))
	state := strings.TrimSpace(lines[1])
	remoteHash := ""
	if len(lines) >= 3 {
		remoteHash = strings.TrimSpace(lines[2])
	}
	if state != "free" && state != "listening" {
		return nil, errors.New("could not determine remote worker state")
	}

	localBin, err := m.resolveBinaryForArch(remoteArch)
	if err != nil {
		return nil, err
	}
	localHash, err := safefs.FileSHA256Hex(localBin)
	if err != nil {
		return nil, fmt.Errorf("hash local binary: %w", err)
	}

	localPort, err := pickFreePort()
	if err != nil {
		return nil, err
	}
	tunnelCtx, cancel := context.WithCancel(context.Background())
	attached := false
	defer func() {
		if !attached {
			cancel()
		}
	}()
	go m.maintainTunnel(tunnelCtx, node, localPort, remotePort)
	client := NewHTTPWorkerClient(fmt.Sprintf("http://127.0.0.1:%d", localPort), node.Token, nil)
	mn := &managedNode{node: node, client: client, cancel: cancel}

	deploy := !strings.HasPrefix(remoteHash, localHash+" ")
	if state == "listening" {
		h, err := m.awaitHealth(ctx, client, 10*time.Second)
		if err != nil {
			return nil, fmt.Errorf("existing SSH worker: %w", err)
		}
		replace, err := m.inspectManagedWorker(mn, h, deploy)
		if err != nil {
			return nil, err
		}
		if !replace {
			m.mu.Lock()
			m.nodes[node.ID] = mn
			m.mu.Unlock()
			attached = true
			return client, nil
		}
		if err := m.replaceWorker(ctx, mn, h); err != nil {
			return nil, err
		}
	}
	if deploy {
		if err := m.uploadBinarySSH(ctx, node, localBin, remoteBin); err != nil {
			return nil, fmt.Errorf("upload remote binary: %w", err)
		}
	}
	extraFlags := ""
	if node.WorkRoot != "" {
		extraFlags += fmt.Sprintf(" --disk-path %s", shellQuote(node.WorkRoot))
	}
	if node.NvidiaSMI != "" {
		extraFlags += fmt.Sprintf(" --nvidia-smi %s", shellQuote(node.NvidiaSMI))
	}
	launchCmd := fmt.Sprintf(
		"setsid nohup %s worker --listen 127.0.0.1:%d --token %s --data-dir %s%s > %s/worker.log 2>&1 < /dev/null &",
		remoteBin, remotePort, shellQuote(node.Token), shellQuote(node.DataDir), extraFlags, remoteDir,
	)
	if _, err := m.runSSHCommand(ctx, node, launchCmd); err != nil {
		return nil, fmt.Errorf("launch remote worker: %w", err)
	}
	if err := m.waitHealth(ctx, client, 10*time.Second); err != nil {
		return nil, err
	}

	m.mu.Lock()
	m.nodes[node.ID] = mn
	m.mu.Unlock()
	attached = true
	return client, nil
}

// Protocol 3 predates /shutdown. Only signal a verified idle managed
// process. Direct workers are always upgraded by their operator.
func (m *Manager) replaceWorker(ctx context.Context, mn *managedNode, h *model.WorkerHealthResponse) error {
	if h.ProtocolVersion != 3 {
		return stopManagedWorker(ctx, mn.client, checkProtocol(h) != nil)
	}
	last, err := mn.client.Health(ctx)
	if err != nil {
		return err
	}
	if last.PID != h.PID || last.ProtocolVersion != 3 || last.Owner != "" || last.RunningCount+last.QueuedCount+last.CompletedCount != 0 {
		return errors.New("old worker changed or still has work")
	}
	n := mn.node
	addr := fmt.Sprintf("127.0.0.1:%d", n.WorkerPort)
	if n.Kind == model.NodeKindSSH {
		_, err = m.runSSHCommand(ctx, n, fmt.Sprintf(`set -e
p=%d
test "$(readlink /proc/$p/exe)" = "$HOME/.local/share/tarmac/tarmac"
test "$(tr '\000' '\n' </proc/$p/cmdline | sed -n '2,4p' | paste -sd ' ')" = "worker --listen %s"
kill -TERM "$p"`, h.PID, addr))
	} else {
		args, readErr := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", h.PID))
		if readErr != nil || !bytes.HasPrefix(args, []byte(m.cfg.SelfBinary+"\x00worker\x00--listen\x00"+addr+"\x00--token\x00"+n.Token+"\x00")) {
			return fmt.Errorf("cannot verify the idle protocol 3 worker (PID %d), stop it manually to finish upgrading", h.PID)
		}
		proc, findErr := os.FindProcess(h.PID)
		if findErr != nil {
			return findErr
		}
		defer proc.Release()
		err = proc.Kill()
	}
	if err != nil {
		return fmt.Errorf("stop idle protocol 3 worker: %w", err)
	}
	return waitWorkerExit(ctx, mn.client)
}

func stopManagedWorker(ctx context.Context, client WorkerClient, force bool) error {
	if err := client.Shutdown(ctx, force); err != nil {
		return fmt.Errorf("shutdown managed worker: %w", err)
	}
	return waitWorkerExit(ctx, client)
}

func waitWorkerExit(ctx context.Context, client WorkerClient) error {
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, err := client.Health(ctx); err != nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errors.New("timed out waiting for managed worker to exit")
		case <-ticker.C:
		}
	}
}

func (m *Manager) maintainTunnel(ctx context.Context, node *model.Node, localPort, remotePort int) {
	backoff := time.Second
	const maxBackoff = 30 * time.Second

	for {
		if ctx.Err() != nil {
			return
		}
		args := sshBaseArgs(node)
		args = append(args,
			"-N",
			"-L", fmt.Sprintf("127.0.0.1:%d:127.0.0.1:%d", localPort, remotePort),
			"-o", "ServerAliveInterval=15",
			"-o", "ServerAliveCountMax=3",
			"-o", "ExitOnForwardFailure=yes",
			sshTarget(node),
		)

		cmd := exec.CommandContext(ctx, "ssh", args...)
		start := time.Now()
		_ = cmd.Run()
		if ctx.Err() != nil {
			return
		}
		if time.Since(start) > 30*time.Second {
			backoff = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, maxBackoff)
	}
}

func (m *Manager) runSSHCommand(ctx context.Context, node *model.Node, remoteCmd string) (string, error) {
	args := append(sshBaseArgs(node), sshTarget(node), remoteCmd)
	cmd := exec.CommandContext(ctx, "ssh", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

func (m *Manager) uploadBinarySSH(ctx context.Context, node *model.Node, localPath, remotePath string) error {
	f, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer f.Close()

	remoteCmd := fmt.Sprintf("cat > %s.tmp && chmod +x %s.tmp && mv %s.tmp %s", remotePath, remotePath, remotePath, remotePath)
	args := append(sshBaseArgs(node), sshTarget(node), remoteCmd)
	cmd := exec.CommandContext(ctx, "ssh", args...)
	cmd.Stdin = f
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func sshBaseArgs(node *model.Node) []string {
	args := []string{"-o", "BatchMode=yes"}
	if node.SSHPort > 0 && node.SSHPort != 22 {
		args = append(args, "-p", strconv.Itoa(node.SSHPort))
	}
	return args
}

func sshTarget(node *model.Node) string {
	if node.SSHUser != "" {
		return node.SSHUser + "@" + node.SSHHost
	}
	return node.SSHHost
}

// SSHProbeResult holds remote host diagnostics returned by ProbeSSHNode.
type SSHProbeResult struct {
	Arch        string
	GPUCount    int
	DiskFreeGB  float64
	ResolvedSSH string
}

// ProbeSSHNode checks SSH connectivity, architecture, GPU count, and free disk space.
func ProbeSSHNode(ctx context.Context, host, user string, port int, nvidiaSMI, workRoot, dataDir string) (SSHProbeResult, error) {
	if host == "" {
		return SSHProbeResult{}, fmt.Errorf("%w: ssh_host is required", model.ErrInvalidInput)
	}
	probeCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	resolved := ResolveSSHConfig(probeCtx, host, user, port)

	target := host
	if user != "" {
		target = user + "@" + host
	}
	args := []string{"-o", "ConnectTimeout=8", "-o", "BatchMode=yes"}
	if port > 0 && port != 22 {
		args = append(args, "-p", strconv.Itoa(port))
	}
	if nvidiaSMI == "" {
		nvidiaSMI = "nvidia-smi"
	}
	probeDir := workRoot
	if probeDir == "" {
		probeDir = dataDir
	}
	switch {
	case probeDir == "":
		probeDir = "$HOME"
	case strings.HasPrefix(probeDir, "~/"):
		probeDir = `"$HOME/` + probeDir[2:] + `"`
	case probeDir == "~":
		probeDir = `"$HOME"`
	default:
		probeDir = `"` + strings.ReplaceAll(probeDir, `"`, `\"`) + `"`
	}
	probeCmd := fmt.Sprintf(
		`uname -m; echo "---"; (%s -L 2>/dev/null | wc -l) || echo 0; echo "---"; d=%s; while [ ! -e "$d" ] && [ "$d" != "/" ] && [ "$d" != "." ]; do d=$(dirname "$d"); done; (df -BG --output=avail "$d" 2>/dev/null || df -BG --output=avail "$HOME" 2>/dev/null || df -BG --output=avail / 2>/dev/null) | tail -1 || echo 0G`,
		nvidiaSMI, probeDir,
	)
	cmd := exec.CommandContext(probeCtx, "ssh", append(args, target, probeCmd)...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return SSHProbeResult{ResolvedSSH: resolved}, errors.New(msg)
	}
	parts := strings.Split(stdout.String(), "---")
	res := SSHProbeResult{ResolvedSSH: resolved}
	if len(parts) >= 1 {
		res.Arch = strings.TrimSpace(parts[0])
	}
	if len(parts) >= 2 {
		res.GPUCount, _ = strconv.Atoi(strings.TrimSpace(parts[1]))
	}
	if len(parts) >= 3 {
		dfStr := strings.TrimSuffix(strings.TrimSpace(parts[2]), "G")
		res.DiskFreeGB, _ = strconv.ParseFloat(strings.TrimSpace(dfStr), 64)
	}
	return res, nil
}

func (m *Manager) resolveBinaryForArch(remoteArch string) (string, error) {
	localArch := normalizeArch(runtime.GOARCH)
	if remoteArch == localArch && m.cfg.SelfBinary != "" {
		return m.cfg.SelfBinary, nil
	}
	if m.cfg.BinaryCache != "" {
		candidate := filepath.Join(m.cfg.BinaryCache, "tarmac-linux-"+remoteArch)
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("cross-architecture deploy unsupported: local=%s remote=%s (no cached binary in %q)", localArch, remoteArch, m.cfg.BinaryCache)
}

func normalizeArch(arch string) string {
	switch strings.ToLower(strings.TrimSpace(arch)) {
	case "x86_64", "amd64":
		return "amd64"
	case "aarch64", "arm64":
		return "arm64"
	default:
		return arch
	}
}

func pickFreePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

var errProtocolMismatch = errors.New("controller and worker protocols differ")

func (m *Manager) CheckHealth(ctx context.Context, client WorkerClient) (*model.WorkerHealthResponse, error) {
	health, err := client.Health(ctx)
	if err != nil {
		return nil, err
	}
	return health, checkProtocol(health)
}

func checkProtocol(h *model.WorkerHealthResponse) error {
	if h.ProtocolVersion != model.WorkerProtocolVersion {
		return fmt.Errorf("%w (controller %d, worker %d): update and restart the worker", errProtocolMismatch, model.WorkerProtocolVersion, h.ProtocolVersion)
	}
	return nil
}

func (m *Manager) inspectManagedWorker(mn *managedNode, h *model.WorkerHealthResponse, binaryChanged bool) (bool, error) {
	if h.Owner != "" || h.PID <= 1 {
		return false, errors.New("cannot verify managed worker ownership")
	}
	// Protocol 3 shares the status, reports, logs and ACK endpoints. Never
	// submit new jobs to it or reconcile a queue that v4 cannot represent.
	if h.ProtocolVersion == 3 {
		if h.QueuedCount != 0 {
			return false, errors.New("waiting for the old worker queue to drain before upgrade")
		}
		mn.draining = h.RunningCount > 0 || h.CompletedCount > 0
		return !mn.draining, nil
	}
	if checkProtocol(h) != nil {
		return true, nil
	}
	if !binaryChanged && h.Version == m.cfg.Version {
		return false, nil
	}
	mn.draining = h.RunningCount > 0 || h.CompletedCount > 0
	return !mn.draining, nil
}

func (m *Manager) waitHealth(ctx context.Context, client WorkerClient, timeout time.Duration) error {
	h, err := m.awaitHealth(ctx, client, timeout)
	if err != nil {
		return err
	}
	if err := checkProtocol(h); err != nil {
		return err
	}
	if h.Version != m.cfg.Version {
		return fmt.Errorf("started worker %q, expected build %q", h.Version, m.cfg.Version)
	}
	return nil
}

func (m *Manager) awaitHealth(ctx context.Context, client WorkerClient, timeout time.Duration) (*model.WorkerHealthResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		h, err := client.Health(ctx)
		var httpErr *HTTPStatusError
		if err == nil || errors.As(err, &httpErr) {
			return h, err
		}
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("worker health check: %w", err)
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
