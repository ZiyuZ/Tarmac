package main

import (
	"fmt"
	"os"

	"github.com/ZiyuZ/Tarmac/internal/cli"
	"github.com/ZiyuZ/Tarmac/internal/worker"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == worker.SandboxExecArg {
		if err := worker.RunSandboxExec(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(126)
		}
		return
	}
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
