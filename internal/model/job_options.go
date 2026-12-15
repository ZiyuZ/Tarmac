package model

import (
	"fmt"
	"path/filepath"
	"strings"
)

// JobOptions is the input shared by submission and edits. Absence leaves a
// default or existing value in place. An explicit zero, false or empty list
// replaces it. Identity, queue operations and runtime data stay separate.
type JobOptions struct {
	Command        []string          `json:"command,omitzero" yaml:"command,omitempty"`
	WorkDir        *string           `json:"work_dir,omitzero" yaml:"work_dir,omitempty"`
	CleanWorkspace *bool             `json:"clean_workspace,omitzero" yaml:"clean_workspace,omitempty"`
	InjectPython   *bool             `json:"inject_python,omitzero" yaml:"inject_python,omitempty"`
	Env            map[string]string `json:"env,omitzero" yaml:"env,omitempty"`
	Node           *string           `json:"node,omitzero" yaml:"node,omitempty"`
	RequireTags    []string          `json:"require_tags,omitzero" yaml:"require_tags,omitempty"`
	GPUs           *int              `json:"gpus,omitzero" yaml:"gpus,omitempty"`
	MinVRAMMB      *int              `json:"min_vram_mb,omitzero" yaml:"min_vram_mb,omitempty"`
	MinDiskGB      *int              `json:"min_disk_gb,omitzero" yaml:"min_disk_gb,omitempty"`
	CollectGlob    *string           `json:"collect_glob,omitzero" yaml:"collect_glob,omitempty"`
	MaxRetries     *int              `json:"max_retries,omitzero" yaml:"max_retries,omitempty"`
	DependsOn      []string          `json:"depends_on,omitzero" yaml:"depends_on,omitempty"`
}

// SourceDir canonicalizes a controller-side path without touching the disk.
// A project may be mounted after submission. Empty means no project sync.
func SourceDir(dir string) (string, error) {
	if dir == "" {
		return "", nil
	}
	if strings.TrimSpace(dir) == "" || strings.ContainsRune(dir, 0) {
		return "", fmt.Errorf("%w: invalid source directory", ErrInvalidInput)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("%w: working directory: %v", ErrInvalidInput, err)
	}
	return abs, nil
}

func (o JobOptions) Apply(j *Job) error {
	if o.Command != nil {
		j.Command = o.Command
	}
	if o.WorkDir != nil {
		dir, err := SourceDir(*o.WorkDir)
		if err != nil {
			return err
		}
		j.WorkDir = dir
	}
	if o.CleanWorkspace != nil {
		j.CleanWorkspace = *o.CleanWorkspace
	}
	if o.InjectPython != nil {
		j.InjectPython = *o.InjectPython
	}
	if o.Env != nil {
		j.Env = o.Env
	}
	if o.Node != nil {
		j.NodeReq = strings.TrimSpace(*o.Node)
	}
	if j.NodeReq == "" {
		j.NodeReq = "auto"
	}
	if o.RequireTags != nil {
		j.RequireTags = o.RequireTags
	}
	if o.GPUs != nil {
		j.GPUs = *o.GPUs
	}
	if o.MinVRAMMB != nil {
		j.MinVRAMMB = *o.MinVRAMMB
	}
	if o.MinDiskGB != nil {
		j.MinDiskGB = *o.MinDiskGB
	}
	if o.CollectGlob != nil {
		j.CollectGlob = strings.TrimSpace(*o.CollectGlob)
	}
	if o.MaxRetries != nil {
		j.MaxRetries = *o.MaxRetries
	}
	if o.DependsOn != nil {
		j.DependsOn = o.DependsOn
	}
	return nil
}

// Empty distinguishes an absent field from an explicit empty collection.
func (o JobOptions) Empty() bool {
	return o.Command == nil && o.WorkDir == nil && o.CleanWorkspace == nil && o.InjectPython == nil &&
		o.Env == nil && o.Node == nil && o.RequireTags == nil && o.GPUs == nil && o.MinVRAMMB == nil &&
		o.MinDiskGB == nil && o.CollectGlob == nil && o.MaxRetries == nil && o.DependsOn == nil
}
