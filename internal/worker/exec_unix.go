//go:build !windows

package worker

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

func acquireLockFile(lockPath string) (*os.File, error) {
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, fmt.Errorf("open lock file: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("%w: %v", errOutputDirLocked, err)
	}
	return f, nil
}

func releaseLockFile(f *os.File) {
	if f == nil {
		return
	}
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	_ = f.Close()
}

func buildSubprocessCmd(command []string) *exec.Cmd {
	if len(command) == 1 {
		return exec.Command("bash", "-lc", command[0])
	}
	args := make([]string, 0, len(command)+3)
	args = append(args, "-lc", `exec "$@"`, "_")
	args = append(args, command...)
	return exec.Command("bash", args...)
}

func configureProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func resolveProcessGroupID(pid int) int {
	pgid, err := syscall.Getpgid(pid)
	if err != nil {
		return pid
	}
	return pgid
}

func extractExitStatus(err error) (exitCode int, sigName string) {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok {
			if ws.Signaled() {
				sig := ws.Signal()
				return 128 + int(sig), sig.String()
			}
			return ws.ExitStatus(), ""
		}
		return exitErr.ExitCode(), ""
	}
	return 1, ""
}

func isOOMExit(cancelled bool, exitCode int, sigName string) bool {
	return !cancelled && (exitCode == 137 || sigName == syscall.SIGKILL.String())
}

func terminateProcessTree(pgid int) {
	if pgid > 0 {
		_ = syscall.Kill(-pgid, syscall.SIGTERM)
	}
}

func killProcessTree(pgid int) bool {
	return pgid > 0 && syscall.Kill(-pgid, syscall.SIGKILL) == nil
}
