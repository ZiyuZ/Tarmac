package model

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

// JobConfig is the editable submission data, before node and worker environment
// variables are applied. Immutable job metadata stays on the job itself.
type JobConfig struct {
	WorkDir        string            `json:"work_dir"`
	CleanWorkspace bool              `json:"clean_workspace"`
	InjectPython   bool              `json:"inject_python"`
	CollectGlob    string            `json:"collect_glob"`
	DependsOn      []string          `json:"depends_on"`
	Command        []string          `json:"command"`
	Env            map[string]string `json:"env"`
	Node           string            `json:"node"`
	RequireTags    []string          `json:"require_tags"`
	GPUs           int               `json:"gpus"`
	MinVRAMMB      int               `json:"min_vram_mb"`
	MinDiskGB      int               `json:"min_disk_gb"`
	MaxRetries     int               `json:"max_retries"`
}

type JobRevision struct {
	Revision  int       `json:"revision"`
	CreatedAt int64     `json:"created_at"`
	Config    JobConfig `json:"config"`
	Attempts  []int     `json:"attempts"`
}

func (j *Job) Config() JobConfig {
	return JobConfig{
		WorkDir: j.WorkDir, CleanWorkspace: j.CleanWorkspace, InjectPython: j.InjectPython,
		CollectGlob: j.CollectGlob, DependsOn: j.DependsOn,
		Command: j.Command, Env: j.Env, Node: j.NodeReq, RequireTags: j.RequireTags,
		GPUs: j.GPUs, MinVRAMMB: j.MinVRAMMB, MinDiskGB: j.MinDiskGB, MaxRetries: j.MaxRetries,
	}
}

func (a JobConfig) Equal(b JobConfig) bool {
	return a.WorkDir == b.WorkDir && a.CleanWorkspace == b.CleanWorkspace && a.InjectPython == b.InjectPython &&
		a.CollectGlob == b.CollectGlob && slices.Equal(a.DependsOn, b.DependsOn) && a.MaxRetries == b.MaxRetries &&
		a.Node == b.Node && a.GPUs == b.GPUs && a.MinVRAMMB == b.MinVRAMMB && a.MinDiskGB == b.MinDiskGB &&
		slices.Equal(a.Command, b.Command) && slices.Equal(a.RequireTags, b.RequireTags) && maps.Equal(a.Env, b.Env)
}

func (cfg JobConfig) Validate() error {
	if len(cfg.Command) == 0 || strings.TrimSpace(cfg.Command[0]) == "" {
		return fmt.Errorf("%w: command is required", ErrInvalidInput)
	}
	for _, arg := range cfg.Command {
		if strings.ContainsRune(arg, 0) {
			return fmt.Errorf("%w: command contains NUL", ErrInvalidInput)
		}
	}
	if cfg.CleanWorkspace && cfg.WorkDir == "" {
		return fmt.Errorf("%w: clean_workspace requires a work_dir", ErrInvalidInput)
	}
	if strings.ContainsRune(cfg.WorkDir, 0) || strings.ContainsRune(cfg.CollectGlob, 0) {
		return fmt.Errorf("%w: invalid directory or artifact pattern", ErrInvalidInput)
	}
	for _, glob := range strings.Split(cfg.CollectGlob, ",") {
		if _, err := filepath.Match(strings.TrimSpace(glob), ""); err != nil {
			return fmt.Errorf("%w: invalid artifact glob %q", ErrInvalidInput, glob)
		}
	}
	if cfg.MaxRetries < 0 {
		return fmt.Errorf("%w: max_retries must be >= 0", ErrInvalidInput)
	}
	if cfg.GPUs < 0 || cfg.MinVRAMMB < 0 || cfg.MinDiskGB < 0 {
		return fmt.Errorf("%w: gpus, min_vram_mb and min_disk_gb must be >= 0", ErrInvalidInput)
	}
	for k, v := range cfg.Env {
		if strings.TrimSpace(k) == "" || strings.ContainsAny(k, "=\x00") || strings.ContainsRune(v, 0) {
			return fmt.Errorf("%w: invalid job environment", ErrInvalidInput)
		}
	}
	for _, tag := range cfg.RequireTags {
		if strings.TrimSpace(tag) == "" || strings.ContainsRune(tag, 0) {
			return fmt.Errorf("%w: invalid required tag", ErrInvalidInput)
		}
	}
	if strings.ContainsRune(cfg.Node, 0) {
		return fmt.Errorf("%w: invalid node", ErrInvalidInput)
	}
	return nil
}

// NeedsWorkspaceReset is consumed only once, without rewriting the submitted config.
func (job *Job) NeedsWorkspaceReset() bool {
	return job.CleanWorkspace && !job.WorkspaceCleaned
}

// ResetForQueue drops execution state, preserving the config and attempt count.
func (job *Job) ResetForQueue() {
	job.GitCommit = ""
	job.GitDirty = false
	job.SyncSummary = nil
	job.OutputDir = ""
	job.Status = JobStatusQueued
	job.SilentCancel = false
	job.AssignedNode = ""
	job.AssignedGPUs = nil
	job.ExecutionID = ""
	job.StorageID = ""
	job.Artifacts = nil
	job.ExitCode = nil
	job.FailureKind = ""
	job.FailureReason = ""
	job.StartedAt = 0
	job.Progress = nil
	job.FinishedAt = 0
}
