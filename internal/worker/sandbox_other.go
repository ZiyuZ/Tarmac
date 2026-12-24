//go:build !linux

package worker

import (
	"errors"
	"os/exec"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// SandboxExecArg is the internal re-exec marker (Linux Landlock only).
const SandboxExecArg = "__sandbox-exec"

func buildJobCmd(req model.WorkerExecRequest, _ []string) (*exec.Cmd, error) {
	return buildSubprocessCmd(req.Command), nil
}

// RunSandboxExec is only supported on Linux.
func RunSandboxExec(_ []string) error {
	return errors.New("sandbox exec is only supported on Linux")
}
