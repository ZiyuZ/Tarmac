//go:build !unix

package gpu

import "os/exec"

func configureProbe(cmd *exec.Cmd) {}
