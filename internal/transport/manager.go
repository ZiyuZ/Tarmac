package transport

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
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

// NewManager creates a new transport Manager.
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

// Client returns the active WorkerClient for nodeID, if connected.
func (m *Manager) Client(nodeID string) (WorkerClient, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	mn, ok := m.nodes[nodeID]
	if !ok {
		return nil, false
	}
	return mn.client, true
}

// RegisterDirect registers an already-running WorkerClient for a node (useful in tests or pre-started workers).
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

// StartNode starts or connects to the worker for the given node.
func (m *Manager) StartNode(ctx context.Context, node *model.Node) (WorkerClient, error) {
	if node == nil || node.ID == "" {
		return nil, fmt.Errorf("%w: node is required", model.ErrInvalidInput)
	}

	if existing, ok := m.Client(node.ID); ok {
		if _, err := m.CheckHealth(ctx, existing); err == nil {
			return existing, nil
		}
		m.StopNode(node.ID, true)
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

// StopNode stops the tunnel/local worker for nodeID.
// SSH workers run independently of their tunnel. stopLocal controls local workers.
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

// DetachAll closes all SSH tunnels and detaches without killing running remote workers.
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

	// 1. Probe remote architecture.
	archOut, err := m.runSSHCommand(ctx, node, "uname -m")
	if err != nil {
		return nil, fmt.Errorf("probe remote arch: %w", err)
	}
	remoteArch := normalizeArch(strings.TrimSpace(archOut))

	localBin, err := m.resolveBinaryForArch(remoteArch)
	if err != nil {
		return nil, err
	}
	localHash, err := fileSHA256(localBin)
	if err != nil {
		return nil, fmt.Errorf("hash local binary: %w", err)
	}

	// 2. Check remote binary hash and deploy if missing/mismatched.
	remoteDir := "~/.local/share/tarmac"
	remoteBin := remoteDir + "/tarmac"
	hashCmd := fmt.Sprintf("mkdir -p %s && (sha256sum %s 2>/dev/null || shasum -a 256 %s 2>/dev/null || true)", remoteDir, remoteBin, remoteBin)
	remoteHashOut, err := m.runSSHCommand(ctx, node, hashCmd)
	if err != nil {
		return nil, fmt.Errorf("check remote binary: %w", err)
	}
	if !strings.HasPrefix(strings.TrimSpace(remoteHashOut), localHash) {
		if err := m.uploadBinarySSH(ctx, node, localBin, remoteBin); err != nil {
			return nil, fmt.Errorf("upload remote binary: %w", err)
		}
		// Binary changed: stop any previous worker on remotePort so the new binary takes effect.
		killCmd := fmt.Sprintf(`pkill -f "tarmac worker --listen 127.0.0.1:%d" 2>/dev/null || true; sleep 0.3`, remotePort)
		_, _ = m.runSSHCommand(ctx, node, killCmd)
	}

	// 3. Launch detached remote worker if not already listening.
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

	// 4. Start persistent SSH port-forwarding tunnel with exponential backoff.
	localPort, err := pickFreePort()
	if err != nil {
		return nil, err
	}
	tunnelCtx, cancel := context.WithCancel(context.Background())
	go m.maintainTunnel(tunnelCtx, node, localPort, remotePort)

	client := NewHTTPWorkerClient(fmt.Sprintf("http://127.0.0.1:%d", localPort), node.Token, nil)
	if err := m.waitHealth(ctx, client, 10*time.Second); err != nil {
		// If a stale worker with an old token is holding remotePort, stop it and relaunch cleanly.
		if strings.Contains(err.Error(), "401") {
			killCmd := fmt.Sprintf(`pkill -f "tarmac worker --listen 127.0.0.1:%d" 2>/dev/null || true; sleep 0.3`, remotePort)
			_, _ = m.runSSHCommand(ctx, node, killCmd)
			if _, lerr := m.runSSHCommand(ctx, node, launchCmd); lerr == nil {
				err = m.waitHealth(ctx, client, 10*time.Second)
			}
		}
		if err != nil {
			cancel()
			return nil, fmt.Errorf("tunnel health check failed: %w", err)
		}
	}

	m.mu.Lock()
	m.nodes[node.ID] = &managedNode{
		node:   node,
		client: client,
		cancel: cancel,
	}
	m.mu.Unlock()
	return client, nil
}

func (m *Manager) maintainTunnel(ctx context.Context, node *model.Node, localPort, remotePort int) {
	backoff := time.Second
	const maxBackoff = 30 * time.Second

	for {
		if ctx.Err() != nil {
			return
		}
		args := m.sshBaseArgs(node)
		args = append(args,
			"-N",
			"-L", fmt.Sprintf("127.0.0.1:%d:127.0.0.1:%d", localPort, remotePort),
			"-o", "ServerAliveInterval=15",
			"-o", "ServerAliveCountMax=3",
			"-o", "ExitOnForwardFailure=yes",
			sshTarget(node),
		)

		cmd := exec.CommandContext(ctx, "ssh", args...)
		var cleanup func()
		if node.AuthMode == model.AuthModePassword && node.PasswordEnc != "" {
			extraEnv, cfn, err := PrepareAskpassEnv(m.cfg.SelfBinary, node.PasswordEnc)
			if err == nil {
				cmd.Env = append(os.Environ(), extraEnv...)
				cleanup = cfn
			}
		}

		start := time.Now()
		_ = cmd.Run()
		if cleanup != nil {
			cleanup()
		}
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
		backoff *= 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}
	}
}

func (m *Manager) runSSHCommand(ctx context.Context, node *model.Node, remoteCmd string) (string, error) {
	args := append(m.sshBaseArgs(node), sshTarget(node), remoteCmd)
	cmd := exec.CommandContext(ctx, "ssh", args...)
	var cleanup func()
	if node.AuthMode == model.AuthModePassword && node.PasswordEnc != "" {
		extraEnv, cfn, err := PrepareAskpassEnv(m.cfg.SelfBinary, node.PasswordEnc)
		if err != nil {
			return "", err
		}
		cmd.Env = append(os.Environ(), extraEnv...)
		cleanup = cfn
	}
	if cleanup != nil {
		defer cleanup()
	}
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
	args := append(m.sshBaseArgs(node), sshTarget(node), remoteCmd)
	cmd := exec.CommandContext(ctx, "ssh", args...)
	cmd.Stdin = f

	var cleanup func()
	if node.AuthMode == model.AuthModePassword && node.PasswordEnc != "" {
		extraEnv, cfn, err := PrepareAskpassEnv(m.cfg.SelfBinary, node.PasswordEnc)
		if err != nil {
			return err
		}
		cmd.Env = append(os.Environ(), extraEnv...)
		cleanup = cfn
	}
	if cleanup != nil {
		defer cleanup()
	}

	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func (m *Manager) sshBaseArgs(node *model.Node) []string {
	var args []string
	if node.AuthMode != model.AuthModePassword {
		args = append(args, "-o", "BatchMode=yes")
	}
	if node.SSHPort > 0 && node.SSHPort != 22 {
		args = append(args, "-p", strconv.Itoa(node.SSHPort))
	}
	return args
}

// BuildSSHArgsForRSync builds `-e` ssh command string and optional askpass env for rsync.
func BuildSSHArgsForRSync(node *model.Node, selfBinary string) (sshCmd string, env []string, cleanup func(), err error) {
	parts := []string{"ssh"}
	if node.AuthMode != model.AuthModePassword {
		parts = append(parts, "-o", "BatchMode=yes")
	}
	if node.SSHPort > 0 && node.SSHPort != 22 {
		parts = append(parts, "-p", strconv.Itoa(node.SSHPort))
	}
	if node.AuthMode == model.AuthModePassword && node.PasswordEnc != "" {
		env, cleanup, err = PrepareAskpassEnv(selfBinary, node.PasswordEnc)
		if err != nil {
			return "", nil, nil, err
		}
	}
	return strings.Join(parts, " "), env, cleanup, nil
}

// SSHTarget returns user@host or host for SSH/rsync.
func SSHTarget(node *model.Node) string {
	return sshTarget(node)
}

func sshTarget(node *model.Node) string {
	if node.SSHUser != "" {
		return node.SSHUser + "@" + node.SSHHost
	}
	return node.SSHHost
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

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func pickFreePort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}

var errVersionMismatch = errors.New("controller and worker versions differ")

// CheckHealth is the handshake for every node type, including connection tests.
func (m *Manager) CheckHealth(ctx context.Context, client WorkerClient) (*model.WorkerHealthResponse, error) {
	health, err := client.Health(ctx)
	if err != nil {
		return nil, err
	}
	if health.Version != m.cfg.Version {
		return nil, fmt.Errorf("%w (controller %q, worker %q): install %s on the worker and restart it", errVersionMismatch, m.cfg.Version, health.Version, m.cfg.Version)
	}
	return health, nil
}

func (m *Manager) waitHealth(ctx context.Context, client WorkerClient, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		_, lastErr = m.CheckHealth(ctx, client)
		if lastErr == nil || errors.Is(lastErr, errVersionMismatch) {
			return lastErr
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	if lastErr == nil {
		lastErr = errors.New("health check timeout")
	}
	return lastErr
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
