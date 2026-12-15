package cli

import (
	"errors"
	"flag"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

type envChange struct {
	key, value string
	unset      bool
}

// run and edit accept the same execution configuration. Identity, batch
// policies and the concurrency checks on edits belong to their own commands.
type jobFlags struct {
	workDir, node, collect          string
	tags, after                     stringSliceFlag
	gpus, minVRAM, minDisk, retries int
	clean, injectPython             bool
	env                             []envChange
}

func addJobFlags(fs *flag.FlagSet, editing bool) *jobFlags {
	var f jobFlags
	dirHelp := "Controller source `DIR` ('' skips project sync)"
	if !editing {
		dirHelp += ". Defaults to the batch project or the CLI working directory for a new batch"
	}
	fs.StringVar(&f.workDir, "work-dir", "", dirHelp)
	fs.StringVar(&f.workDir, "w", "", "Shorthand for --work-dir")
	fs.BoolVar(&f.clean, "clean", false, "Reset the remote workspace before sync (requires a source directory)")
	fs.BoolVar(&f.injectPython, "inject-python", false, "Temporarily add the bundled tarmac module to PYTHONPATH")
	fs.StringVar(&f.collect, "collect", "", "Additional artifact file globs (e.g. '*.json,*.png')")
	fs.Var(&f.after, "after", "Dependencies by batch-local name or job ID (repeatable or comma-separated)")
	fs.StringVar(&f.node, "node", "", "Target node ID or 'auto'")
	fs.Var(&f.tags, "require", "Required node tags (repeatable or comma-separated)")
	fs.IntVar(&f.gpus, "gpus", 0, "GPU slots to allocate (0 for CPU-only)")
	fs.IntVar(&f.gpus, "g", 0, "Shorthand for --gpus")
	fs.IntVar(&f.minVRAM, "min-vram", 0, "Minimum free VRAM per GPU in MB")
	fs.IntVar(&f.minDisk, "min-disk", 0, "Minimum free disk in GB")
	fs.IntVar(&f.retries, "retries", 0, "Automatic retries after failure (0 disables retries)")
	fs.IntVar(&f.retries, "r", 0, "Shorthand for --retries")

	// flag.Func includes the argument in a parse error. Validate separately
	// so malformed environment arguments never print secrets to stderr.
	fs.Func("env", "Set `KEY=VALUE` (repeatable)", func(s string) error {
		key, value, ok := strings.Cut(s, "=")
		if !ok {
			key = ""
		}
		f.env = append(f.env, envChange{key: key, value: value})
		return nil
	})
	if editing {
		fs.Func("unset-env", "Remove KEY (repeatable)", func(key string) error {
			f.env = append(f.env, envChange{key: key, unset: true})
			return nil
		})
	}
	return &f
}

// Only send explicit flags. False, zero, and an empty list are all meaningful
// changes when editing and a missing field can inherit a submission default.
func (f *jobFlags) options(fs *flag.FlagSet) (model.JobOptions, error) {
	var opts model.JobOptions
	if f.retries < 0 {
		return opts, errors.New("retries must be non-negative")
	}
	if f.gpus < 0 || f.minVRAM < 0 || f.minDisk < 0 {
		return opts, errors.New("resource requirements must be non-negative")
	}
	for _, e := range f.env {
		if e.key == "" || strings.TrimSpace(e.key) != e.key || strings.ContainsAny(e.key, "=\x00") || strings.ContainsRune(e.value, 0) {
			return opts, errors.New("expected --env KEY=VALUE or --unset-env KEY")
		}
	}
	workDir, err := model.SourceDir(f.workDir)
	if err != nil {
		return opts, err
	}
	fs.Visit(func(arg *flag.Flag) {
		switch arg.Name {
		case "work-dir", "w":
			opts.WorkDir = &workDir
		case "clean":
			opts.CleanWorkspace = &f.clean
		case "inject-python":
			opts.InjectPython = &f.injectPython
		case "collect":
			opts.CollectGlob = &f.collect
		case "after":
			opts.DependsOn = append([]string{}, f.after...)
		case "node":
			opts.Node = &f.node
		case "require":
			opts.RequireTags = append([]string{}, f.tags...)
		case "gpus", "g":
			opts.GPUs = &f.gpus
		case "min-vram":
			opts.MinVRAMMB = &f.minVRAM
		case "min-disk":
			opts.MinDiskGB = &f.minDisk
		case "retries", "r":
			opts.MaxRetries = &f.retries
		}
	})
	return opts, nil
}

func (f *jobFlags) applyEnv(env map[string]string) map[string]string {
	if len(f.env) == 0 {
		return nil
	}
	if env == nil {
		env = make(map[string]string)
	}
	for _, e := range f.env {
		if e.unset {
			delete(env, e.key)
		} else {
			env[e.key] = e.value
		}
	}
	return env
}
