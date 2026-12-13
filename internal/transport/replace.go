package transport

import (
	"context"
	_ "embed"
	"fmt"
	"os/exec"
	"runtime"
	"strconv"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

//go:embed stop-managed.sh
var stopManagedScript string

// Stop the exact managed worker identified by the authenticated handshake.
// Direct workers are never replaced by the controller.
func (m *Manager) stopManagedWorker(ctx context.Context, node *model.Node, h *model.WorkerHealthResponse) error {
	if h.PID <= 1 || h.Owner != "" {
		return fmt.Errorf("invalid managed worker identity")
	}
	pid := strconv.Itoa(h.PID)
	addr := "127.0.0.1:" + strconv.Itoa(node.WorkerPort)
	switch node.Kind {
	case model.NodeKindSSH:
		cmd := "bash -c " + shellQuote(stopManagedScript) + " tarmac " + pid + " " + addr + " \"$HOME/.local/share/tarmac/tarmac\""
		if _, err := m.runSSHCommand(ctx, node, cmd); err != nil {
			return fmt.Errorf("stop managed SSH worker: %w", err)
		}
	case model.NodeKindLocal:
		cmd := exec.CommandContext(ctx, "bash", "-c", stopManagedScript, "tarmac", pid, addr, m.cfg.SelfBinary)
		if runtime.GOOS == "windows" {
			// Verify the executable and worker arguments before acting on a reported PID.
			cmd = exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", `
$w = Get-CimInstance Win32_Process -Filter "ProcessId = $env:TARMAC_REPLACE_PID"
if (!$w -or $w.ExecutablePath -ne $env:TARMAC_REPLACE_EXE -or !$w.CommandLine.Contains(" worker --listen $env:TARMAC_REPLACE_ADDR ")) { exit 1 }
taskkill /T /F /PID $w.ProcessId
exit $LASTEXITCODE`)
			cmd.Env = append(cmd.Environ(), "TARMAC_REPLACE_PID="+pid, "TARMAC_REPLACE_ADDR="+addr, "TARMAC_REPLACE_EXE="+m.cfg.SelfBinary)
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("stop managed local worker: %w %s", err, strings.TrimSpace(string(out)))
		}
	default:
		return fmt.Errorf("cannot replace unmanaged worker")
	}
	return nil
}
