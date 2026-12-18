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

  from tarmac import job, resources, runtime

  train_dir = resources.path("imagenet") / "train"
  ckpt_path = job.output("checkpoints/best.pt")
  job.progress("download", 3, 10)
  job.message("Input validated")
  job.metrics({"loss": 0.24}, step=3)
  job.result({"score": 0.92}, conclusion="Evaluation finished")

Job identity, outputs and delivery
  job.job_id, job.job_name, job.batch_id, job.execution_id, job.attempt
  job.output_dir, job.artifacts_dir
  job.output(name)
  job.artifact(name)
  job.dep_output(name)          Upstream dependency output dir on this node (TARMAC_DEPS)
  job.dep_names()               Sorted tuple of available upstream dependency names
  job.log(message, fields=None, *, level="INFO", logger="job")
  LogHandler(level=0)           from tarmac import LogHandler
  job.flush(timeout=None)

Progress and measurements
  job.progress(stage, current, total=None)
  job.message(text)
  job.track(iterable, *, stage, total=None, initial=0, min_interval=1.0)
  job.metrics(values, *, step=None, phase=None)

Track the active loop. Validation can start at 0% when training is at 80%.

  job.progress("Epoch 4/10", 80, 100)
  job.progress("Validation", 0, 20)
  job.progress("Validation", 20, 20)
  job.progress("Epoch 4/10", 80, 100)

Keep stage fixed within a loop. Changing it resets ETA and stall timing.
Keep item counts in current and total. Omit total if unknown.
Each stage can reach 100%. Check job status for completion.
job.track(remaining, stage="export", initial=30, total=100) resumes at 30.
Metric series use phase (default train), independent of the stage name.

Configuration and final results
  job.config(values)
  job.result(values=None, *, conclusion=None)

Execution runtime (from tarmac import runtime)
  runtime.enabled               True inside a Tarmac worker
  runtime.node_id               Logical node ID (e.g. carlaw, local)
  runtime.project               Resolved project name
  runtime.gpus                  Allocated GPU count (int)
  runtime.tmp_dir               Isolated scratch dir cleaned on exit (Path or None)

Shared resources on the execution node (from tarmac import resources)
  resources.path(name)          Look up a file or directory by name (or resources[name])
  resources.get(name, default=None)
  resources.names()             Sorted tuple of visible top-level resource names
  resources.project_dir         Create caches for this project (Path or None)
  resources.shared_dir          Create caches shared across this node (Path or None)

resources.path("imagenet") returns a pathlib.Path or raises KeyError.
Project names take priority over shared names in TARMAC_RESOURCES.
See "tarmac skill resources".

Reports use the worker environment automatically. Outside Tarmac, job.enabled
and runtime.enabled are False. Iteration, logs and local output/artifact files
still work.

One-off command without a project copy (explicit opt-in for this job only)
  tarmac run --inject-python -- uv run python -c 'from tarmac import job; job.progress("check", 1, 1)'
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
