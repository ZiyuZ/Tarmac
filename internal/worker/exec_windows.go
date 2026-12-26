//go:build windows

package worker

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"syscall"
)

func acquireLockFile(lockPath string) (*os.File, error) {
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o644)
	if err != nil {
		if os.IsExist(err) {
			return nil, fmt.Errorf("%w: %v", errOutputDirLocked, err)
		}
		return nil, fmt.Errorf("open lock file: %w", err)
	}
	return f, nil
}

func releaseLockFile(f *os.File) {
	if f == nil {
		return
	}
	name := f.Name()
	_ = f.Close()
	if name != "" {
		_ = os.Remove(name)
	}
}

func buildSubprocessCmd(command []string) *exec.Cmd {
	if len(command) == 1 {
		return exec.Command("powershell.exe", "-NoProfile", "-Command", command[0])
	}
	return exec.Command(command[0], command[1:]...)
}

func configureProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP,
	}
}

func resolveProcessGroupID(pid int) int {
	return pid
}

func extractExitStatus(err error) (exitCode int, sigName string) {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), ""
	}
	return 1, ""
}

func isOOMExit(cancelled bool, exitCode int, _ string) bool {
	return !cancelled && exitCode == 137
}

func terminateProcessTree(pgid int) {
	if pgid > 0 {
		_ = exec.Command("taskkill", "/T", "/PID", strconv.Itoa(pgid)).Run()
	}
}

func killProcessTree(pgid int) bool {
	return pgid > 0 && exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pgid)).Run() == nil
}
