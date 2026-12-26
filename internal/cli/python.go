package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/ZiyuZ/Tarmac/python"
)

const pythonHelp = `Tarmac Python SDK (Python 3.9+, standard library only)

Usage:
  tarmac python vendor <dir>           Write tarmac.py into your project
  tarmac python vendor --update <dir>  Overwrite tarmac.py with the bundled version
  tarmac python                        Print the module source

Quick start:
  from tarmac import job, resources, runtime
  job.progress("train", 3, 10)
  job.metrics({"loss": 0.24}, step=3)
  job.result({"score": 0.92}, conclusion="done")

Run "tarmac skill reporting" for the full reporting & SDK reference.
`

func cmdPython(args []string, stdout io.Writer) error {
	if len(args) == 0 {
		_, err := io.WriteString(stdout, python.Module)
		return err
	}
	if args[0] == "vendor" {
		args = args[1:]
	} else if args[0] != "--help" && args[0] != "-h" && args[0] != "help" {
		return fmt.Errorf("unknown python command %q. See tarmac python --help", args[0])
	}
	const usage = "usage: tarmac python vendor [--update] <dir>"
	var dir string
	var update bool
	for _, arg := range args {
		switch arg {
		case "--help", "-h", "help":
			_, err := io.WriteString(stdout, pythonHelp)
			return err
		case "--update":
			update = true
		default:
			if dir != "" || strings.HasPrefix(arg, "-") || strings.TrimSpace(arg) == "" {
				return errors.New(usage)
			}
			dir = arg
		}
	}
	if dir == "" {
		return errors.New(usage)
	}
	target := filepath.Join(dir, python.Filename)
	if err := vendorPython(target, update); err != nil {
		return err
	}
	_, err := fmt.Fprintln(stdout, target)
	return err
}

func vendorPython(target string, update bool) error {
	data := strings.ReplaceAll(python.Module, "\r\n", "\n")
	info, err := os.Lstat(target)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if update {
			return fmt.Errorf("%s does not exist. Run tarmac python vendor %s first", target, filepath.Dir(target))
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, []byte(data), 0o644)
	case err != nil:
		return err
	case !info.Mode().IsRegular():
		return fmt.Errorf("refusing to replace non-regular file %s", target)
	}
	raw, err := os.ReadFile(target)
	if err != nil {
		return err
	}
	if strings.ReplaceAll(string(raw), "\r\n", "\n") == data {
		return nil
	}
	if !update {
		return fmt.Errorf("%s already exists. Use --update to refresh it", target)
	}
	return os.WriteFile(target, []byte(data), info.Mode().Perm())
}
