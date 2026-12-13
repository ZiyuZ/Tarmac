package cli

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/ZiyuZ/Tarmac/python"
)

const pythonHelp = `Tarmac Python SDK (Python 3.9+, standard library only)

  tarmac python vendor <dir>           Write tarmac.py into your project's import path
  tarmac python vendor --update <dir>  Refresh an unmodified generated file
  tarmac python                        Print the module source

Run "tarmac python vendor ." next to the entry script. Include tarmac.py in the
project sync. Your editor, local Python and remote workers use the same file.

  import tarmac as job

  job.progress(30, label="File 3/10")
  job.message("Input validated")
  job.metrics({"loss": 0.24}, step=3)
  job.result({"score": 0.92}, conclusion="Evaluation finished")

Progress and measurements
  job.progress(percent=None, *, label=None)
  job.message(text)
  job.track(iterable, *, total=None, unit=None, min_interval=1.0)
  job.metrics(values, *, step=None, phase="train")

Use job.track(items, unit="File") for automatic labels and percentages.
For manual updates, pass a percentage (0–100), a label, or both. Only
job.message(text) adds a status message. Pass metrics as a dictionary.

Configuration and final results
  job.config(values)
  job.result(values=None, *, conclusion=None)

Logs, output paths and delivery
  job.log(message, fields=None, *, level="INFO", logger="job")
  job.artifact(name)
  job.flush(timeout=None)

Persistent paths on the execution node
  job.project_resources_dir   Current project's datasets and caches
  job.resources_dir           Shared across projects on this node

Both are pathlib.Path values or None if unset.

External paths registered on this node
  job.external_resources["imagenet"]      Current project
  job.external_resources["shared/bert"]   Shared across projects

The worker supplies TARMAC_EXTERNAL_RESOURCES as JSON. The SDK returns a
dictionary of paths, empty if unset. Verify the paths before use.
See "tarmac skill resources".

Reports use the worker environment automatically. Outside Tarmac, job.enabled
is False. Iteration, logs and local artifact files still work.

One-off command without a project copy (explicit opt-in for this job only)
  tarmac run --inject-python -- uv run python -c 'import tarmac as job; job.progress(100)'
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
	path := filepath.Join(dir, python.Filename)
	if err := vendorPython(path, update); err != nil {
		return err
	}
	_, err := fmt.Fprintln(stdout, path)
	return err
}

// Keep the checksum in a Python comment so the module is self-contained.
func vendorSource(src string) string {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	return fmt.Sprintf("# tarmac SDK sha256: %x\n%s", sha256.Sum256([]byte(src)), src)
}

func vendorPython(path string, update bool) error {
	data := vendorSource(python.Module)
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if update {
			return fmt.Errorf("%s does not exist. Run tarmac python vendor %s first", path, filepath.Dir(path))
		}
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return err
		}
		if err := writeModule(file, data); err != nil {
			_ = os.Remove(path)
			return err
		}
		return nil
	case err != nil:
		return err
	case !info.Mode().IsRegular():
		return fmt.Errorf("refusing to replace non-regular file %s", path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	// Git may have checked the file out with Windows line endings.
	current := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if current == data {
		return nil
	}
	_, body, ok := strings.Cut(current, "\n")
	if !ok || current != vendorSource(body) {
		return fmt.Errorf("%s is not an unmodified Tarmac SDK. Choose another directory or review the file first", path)
	}
	if !update {
		return fmt.Errorf("%s already exists. Use --update to refresh it", path)
	}
	// Only replace a verified SDK after the complete new file has been written.
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tarmac-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := writeModule(tmp, data); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), info.Mode().Perm()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func writeModule(f *os.File, data string) error {
	_, err := io.WriteString(f, data)
	return errors.Join(err, f.Close())
}
