package syncer

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/transport"
)

const maxGitDiffBytes = 64 * 1024

// TarmacConfig represents optional project-level .tarmac.toml settings.
type TarmacConfig struct {
	SyncExclude []string `toml:"sync_exclude"`
	PreSync     []string `toml:"pre_sync"`
	PostSync    []string `toml:"post_sync"`
}

// GitSnapshot captures repository state at dispatch time.
type GitSnapshot struct {
	Commit string
	Dirty  bool
	Diff   string
}

// SyncResult holds the outcome of a Sync-on-Dispatch operation.
type SyncResult struct {
	SkippedRSync bool
	TargetDir    string
	Git          GitSnapshot
}

// Syncer handles Sync-on-Dispatch and Git snapshot capture.
type Syncer struct {
	SelfBinary string
}

// New creates a new Syncer.
func New(selfBinary string) *Syncer {
	if selfBinary == "" {
		if exe, err := os.Executable(); err == nil {
			selfBinary = exe
		}
	}
	return &Syncer{SelfBinary: selfBinary}
}

// LoadTarmacConfig reads <dir>/.tarmac.toml if it exists.
func LoadTarmacConfig(dir string) (*TarmacConfig, error) {
	p := filepath.Join(dir, ".tarmac.toml")
	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return &TarmacConfig{}, nil
		}
		return nil, err
	}
	var cfg TarmacConfig
	if _, err := toml.Decode(string(data), &cfg); err != nil {
		return nil, fmt.Errorf("parse .tarmac.toml: %w", err)
	}
	return &cfg, nil
}

// CaptureGitSnapshot collects git HEAD commit, dirty status, and diff (capped at 64KB).
// If dir is not a git repository, it returns an empty GitSnapshot without error.
func CaptureGitSnapshot(ctx context.Context, dir string) GitSnapshot {
	if dir == "" {
		return GitSnapshot{}
	}
	commitOut, err := runGit(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		return GitSnapshot{}
	}
	snap := GitSnapshot{
		Commit: strings.TrimSpace(commitOut),
	}

	statusOut, err := runGit(ctx, dir, "status", "--short")
	if err == nil && strings.TrimSpace(statusOut) != "" {
		snap.Dirty = true
		diffOut, dErr := runGit(ctx, dir, "diff", "HEAD")
		if dErr != nil {
			diffOut, _ = runGit(ctx, dir, "diff")
		}
		if len(diffOut) > maxGitDiffBytes {
			diffOut = diffOut[:maxGitDiffBytes] + "\n... [truncated]"
		}
		snap.Diff = diffOut
	}
	return snap
}

func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return out.String(), nil
}

// Sync performs Sync-on-Dispatch for a job and captures its Git snapshot.
func (s *Syncer) Sync(ctx context.Context, node *model.Node, srcDir, targetDir string) (*SyncResult, error) {
	if srcDir == "" {
		return &SyncResult{SkippedRSync: true, TargetDir: targetDir}, nil
	}
	srcAbs, err := filepath.Abs(srcDir)
	if err != nil {
		return nil, err
	}

	snap := CaptureGitSnapshot(ctx, srcAbs)

	// Local node sharing the exact same workspace path skips rsync.
	if node == nil || node.Kind == model.NodeKindLocal {
		if targetDir == "" {
			return &SyncResult{SkippedRSync: true, TargetDir: srcAbs, Git: snap}, nil
		}
		targetAbs, err := filepath.Abs(targetDir)
		if err == nil && filepath.Clean(targetAbs) == filepath.Clean(srcAbs) {
			return &SyncResult{SkippedRSync: true, TargetDir: srcAbs, Git: snap}, nil
		}
	}

	cfg, err := LoadTarmacConfig(srcAbs)
	if err != nil {
		return nil, err
	}

	for _, hook := range cfg.PreSync {
		if err := runLocalHook(ctx, srcAbs, hook); err != nil {
			return nil, fmt.Errorf("pre_sync hook %q: %w", hook, err)
		}
	}

	args := []string{"-az", "--delete"}
	if _, err := os.Stat(filepath.Join(srcAbs, ".gitignore")); err == nil {
		args = append(args, "--filter=:- .gitignore")
	}
	for _, ex := range cfg.SyncExclude {
		if ex != "" {
			args = append(args, "--exclude="+ex)
		}
	}

	srcSlash := strings.TrimRight(srcAbs, "/") + "/"
	var extraEnv []string
	var cleanup func()

	if node != nil && node.Kind == model.NodeKindSSH {
		sshCmd, env, cfn, err := transport.BuildSSHArgsForRSync(node, s.SelfBinary)
		if err != nil {
			return nil, err
		}
		extraEnv = env
		cleanup = cfn

		// Ensure remote target directory exists before rsync.
		mkdirArgs := append(strings.Fields(sshCmd)[1:], transport.SSHTarget(node), "mkdir -p "+shellQuote(targetDir))
		mkdirCmd := exec.CommandContext(ctx, "ssh", mkdirArgs...)
		if len(extraEnv) > 0 {
			mkdirCmd.Env = append(os.Environ(), extraEnv...)
		}
		if out, err := mkdirCmd.CombinedOutput(); err != nil {
			if cleanup != nil {
				cleanup()
			}
			return nil, fmt.Errorf("mkdir remote target %s: %w: %s", targetDir, err, strings.TrimSpace(string(out)))
		}

		args = append(args, "-e", sshCmd, srcSlash, fmt.Sprintf("%s:%s/", transport.SSHTarget(node), strings.TrimRight(targetDir, "/")))
	} else {
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			return nil, fmt.Errorf("mkdir local target %s: %w", targetDir, err)
		}
		args = append(args, srcSlash, strings.TrimRight(targetDir, "/")+"/")
	}

	if cleanup != nil {
		defer cleanup()
	}

	rsyncCmd := exec.CommandContext(ctx, "rsync", args...)
	if len(extraEnv) > 0 {
		rsyncCmd.Env = append(os.Environ(), extraEnv...)
	}
	var stderr bytes.Buffer
	rsyncCmd.Stderr = &stderr
	if err := rsyncCmd.Run(); err != nil {
		return nil, fmt.Errorf("rsync failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}

	for _, hook := range cfg.PostSync {
		if node != nil && node.Kind == model.NodeKindSSH {
			sshCmd, _, _, _ := transport.BuildSSHArgsForRSync(node, s.SelfBinary)
			remoteHook := fmt.Sprintf("cd %s && %s", shellQuote(targetDir), hook)
			hArgs := append(strings.Fields(sshCmd)[1:], transport.SSHTarget(node), remoteHook)
			hCmd := exec.CommandContext(ctx, "ssh", hArgs...)
			if len(extraEnv) > 0 {
				hCmd.Env = append(os.Environ(), extraEnv...)
			}
			if out, err := hCmd.CombinedOutput(); err != nil {
				return nil, fmt.Errorf("post_sync hook %q: %w: %s", hook, err, strings.TrimSpace(string(out)))
			}
		} else {
			if err := runLocalHook(ctx, targetDir, hook); err != nil {
				return nil, fmt.Errorf("post_sync hook %q: %w", hook, err)
			}
		}
	}

	return &SyncResult{
		SkippedRSync: false,
		TargetDir:    targetDir,
		Git:          snap,
	}, nil
}

func runLocalHook(ctx context.Context, dir, hook string) error {
	cmd := exec.CommandContext(ctx, "bash", "-lc", hook)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
