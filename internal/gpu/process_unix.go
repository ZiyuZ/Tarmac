//go:build unix

package gpu

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// A wrapper around nvidia-smi may have children holding its output pipes.
func configureProbe(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}
