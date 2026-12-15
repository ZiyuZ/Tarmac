package syncer

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/transport"
)

const (
	maxGitDiffBytes        = 64 * 1024
	maxSyncSummaryPaths    = 500
	syncDeleteManifestName = "__tarmac_delete__.json"
)

// TarmacConfig represents optional project-level .tarmac.toml settings.
type TarmacConfig struct {
	Project     string   `toml:"project"`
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
	Mode          model.SyncMode
	TargetDir     string
	Git           GitSnapshot
	UploadedFiles int
	DeletedFiles  int
	Uploaded      []string
	Deleted       []string
}

// Syncer handles pure-Go incremental Sync-on-Dispatch and Git snapshot capture.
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

// ResolveProjectName determines a sanitized project directory name for workDir.
// It checks .tarmac.toml for `project = "..."` first, then falls back to the
// base directory name of workDir, and finally "default".
func ResolveProjectName(workDir string) string {
	if workDir != "" {
		if cfg, err := LoadTarmacConfig(workDir); err == nil && cfg != nil {
			if name := sanitizeProjectName(cfg.Project); name != "" {
				return name
			}
		}
		cleaned := filepath.Clean(workDir)
		base := filepath.Base(cleaned)
		if name := sanitizeProjectName(base); name != "" {
			return name
		}
	}
	return "default"
}

func sanitizeProjectName(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "." || raw == ".." || raw == string(filepath.Separator) || raw == "/" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if !model.ValidProjectName(out) {
		return ""
	}
	return out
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

// Sync performs pure-Go incremental Sync-on-Dispatch over WorkerClient and captures its Git snapshot.
func (s *Syncer) Sync(ctx context.Context, client transport.WorkerClient, node *model.Node, srcDir, targetDir string) (*SyncResult, error) {
	return s.SyncWithReset(ctx, client, node, srcDir, targetDir, false)
}

// SyncWithReset performs Sync-on-Dispatch, optionally wiping the remote targetDir first.
func (s *Syncer) SyncWithReset(ctx context.Context, client transport.WorkerClient, node *model.Node, srcDir, targetDir string, reset bool) (*SyncResult, error) {
	if srcDir == "" {
		if reset {
			return nil, fmt.Errorf("clean_workspace requires a work_dir")
		}
		return &SyncResult{Mode: model.SyncNoWorkDir}, nil
	}
	srcAbs, err := filepath.Abs(srcDir)
	if err != nil {
		return nil, err
	}
	// WalkDir does not follow a symlink at its root. Never send a deletion
	// plan for an empty tree just because the project is a symlink or file.
	srcAbs, err = filepath.EvalSymlinks(srcAbs)
	if err != nil {
		return nil, err
	}
	source, err := os.Stat(srcAbs)
	if err != nil {
		return nil, err
	}
	if !source.IsDir() {
		return nil, fmt.Errorf("work_dir %q is not a directory", srcDir)
	}

	snap := CaptureGitSnapshot(ctx, srcAbs)
	if node == nil || node.Kind == model.NodeKindLocal {
		target, err := os.Stat(targetDir)
		if targetDir == "" || (err == nil && os.SameFile(source, target)) {
			if reset {
				return nil, fmt.Errorf("cannot reset the source work_dir")
			}
			return &SyncResult{Mode: model.SyncLocal, TargetDir: srcAbs, Git: snap}, nil
		}
	}

	if client == nil {
		return nil, fmt.Errorf("worker client is required for sync")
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

	matcher, err := loadIgnoreMatcher(srcAbs, cfg.SyncExclude)
	if err != nil {
		return nil, err
	}

	files, err := collectSyncFiles(srcAbs, matcher)
	if err != nil {
		return nil, fmt.Errorf("scan source dir: %w", err)
	}

	var resourceRoot string
	if node != nil {
		resourceRoot = node.ResourceRoot
	}
	plan, err := client.SyncPlan(ctx, model.SyncPlanRequest{
		ResourceRoot: resourceRoot,
		DestDir:      targetDir,
		Files:        files,
		DeleteExtra:  true,
		Reset:        reset,
	})
	if err != nil {
		return nil, fmt.Errorf("sync plan: %w", err)
	}

	if len(plan.NeedUpload) == 0 && len(plan.ToDelete) == 0 {
		return &SyncResult{
			Mode:          model.SyncTransferred,
			TargetDir:     targetDir,
			Git:           snap,
			UploadedFiles: 0,
			DeletedFiles:  0,
		}, nil
	}

	pr, pw := io.Pipe()
	writeErrCh := make(chan error, 1)
	go func() {
		writeErrCh <- writeTarGzStream(pw, srcAbs, plan.NeedUpload, plan.ToDelete)
	}()

	applyErr := client.SyncApply(ctx, targetDir, resourceRoot, pr)
	_ = pr.Close()
	writeErr := <-writeErrCh

	if applyErr != nil {
		return nil, fmt.Errorf("sync apply: %w", applyErr)
	}
	if writeErr != nil {
		return nil, fmt.Errorf("build sync archive: %w", writeErr)
	}

	for _, hook := range cfg.PostSync {
		if node != nil && node.Kind == model.NodeKindSSH {
			sshCmd, extraEnv, cleanup, err := transport.BuildSSHArgsForRSync(node, s.SelfBinary)
			if err != nil {
				return nil, err
			}
			remoteHook := fmt.Sprintf("cd %s && %s", shellQuote(targetDir), hook)
			hArgs := append(strings.Fields(sshCmd)[1:], transport.SSHTarget(node), remoteHook)
			hCmd := exec.CommandContext(ctx, "ssh", hArgs...)
			if len(extraEnv) > 0 {
				hCmd.Env = append(os.Environ(), extraEnv...)
			}
			out, err := hCmd.CombinedOutput()
			if cleanup != nil {
				cleanup()
			}
			if err != nil {
				return nil, fmt.Errorf("post_sync hook %q: %w: %s", hook, err, strings.TrimSpace(string(out)))
			}
		} else if node == nil || node.Kind == model.NodeKindLocal {
			if err := runLocalHook(ctx, targetDir, hook); err != nil {
				return nil, fmt.Errorf("post_sync hook %q: %w", hook, err)
			}
		}
	}

	return &SyncResult{
		Mode:          model.SyncTransferred,
		TargetDir:     targetDir,
		Git:           snap,
		UploadedFiles: len(plan.NeedUpload),
		DeletedFiles:  len(plan.ToDelete),
		Uploaded:      capPaths(plan.NeedUpload, maxSyncSummaryPaths),
		Deleted:       capPaths(plan.ToDelete, maxSyncSummaryPaths),
	}, nil
}

func capPaths(paths []string, limit int) []string {
	if len(paths) == 0 {
		return nil
	}
	if len(paths) <= limit {
		out := make([]string, len(paths))
		copy(out, paths)
		return out
	}
	out := make([]string, limit)
	copy(out, paths[:limit])
	return out
}

func collectSyncFiles(srcAbs string, matcher *ignoreMatcher) ([]model.SyncFileMeta, error) {
	var files []model.SyncFileMeta
	err := filepath.WalkDir(srcAbs, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == srcAbs {
			return nil
		}
		relOS, err := filepath.Rel(srcAbs, p)
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(relOS)

		// Always skip internal/system directories.
		if d.IsDir() {
			base := d.Name()
			if base == ".git" || base == ".tarmac" || base == ".cache" || base == ".local" {
				return filepath.SkipDir
			}
			if matcher.Match(rel, true) {
				return filepath.SkipDir
			}
			return nil
		}

		// Skip symlinks/irregular files; only sync regular files.
		if !d.Type().IsRegular() {
			return nil
		}
		if matcher.Match(rel, false) {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return err
		}
		sum, err := fileSHA256Hex(p)
		if err != nil {
			return err
		}
		files = append(files, model.SyncFileMeta{
			Path:   rel,
			Size:   info.Size(),
			SHA256: sum,
			Mode:   uint32(info.Mode().Perm()),
		})
		return nil
	})
	return files, err
}

func writeTarGzStream(pw *io.PipeWriter, srcAbs string, needUpload, toDelete []string) error {
	gw := gzip.NewWriter(pw)
	tw := tar.NewWriter(gw)

	closeWithErr := func(err error) error {
		_ = tw.Close()
		_ = gw.Close()
		_ = pw.CloseWithError(err)
		return err
	}

	if len(toDelete) > 0 {
		data, err := json.Marshal(toDelete)
		if err != nil {
			return closeWithErr(err)
		}
		hdr := &tar.Header{
			Name: syncDeleteManifestName,
			Mode: 0o644,
			Size: int64(len(data)),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return closeWithErr(err)
		}
		if _, err := tw.Write(data); err != nil {
			return closeWithErr(err)
		}
	}

	for _, rel := range needUpload {
		full := filepath.Join(srcAbs, filepath.FromSlash(rel))
		info, err := os.Stat(full)
		if err != nil {
			return closeWithErr(err)
		}
		f, err := os.Open(full)
		if err != nil {
			return closeWithErr(err)
		}
		hdr := &tar.Header{
			Name:    rel,
			Mode:    int64(info.Mode().Perm()),
			Size:    info.Size(),
			ModTime: info.ModTime(),
		}
		if err := tw.WriteHeader(hdr); err != nil {
			_ = f.Close()
			return closeWithErr(err)
		}
		if _, err := io.Copy(tw, f); err != nil {
			_ = f.Close()
			return closeWithErr(err)
		}
		_ = f.Close()
	}

	if err := tw.Close(); err != nil {
		_ = gw.Close()
		_ = pw.CloseWithError(err)
		return err
	}
	if err := gw.Close(); err != nil {
		_ = pw.CloseWithError(err)
		return err
	}
	return pw.Close()
}

type ignoreRule struct {
	pattern  string
	negate   bool
	dirOnly  bool
	anchored bool
}

type ignoreMatcher struct {
	rules []ignoreRule
}

func loadIgnoreMatcher(srcAbs string, extraExcludes []string) (*ignoreMatcher, error) {
	m := &ignoreMatcher{}
	if f, err := os.Open(filepath.Join(srcAbs, ".gitignore")); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			m.addPattern(sc.Text())
		}
		_ = f.Close()
	}
	for _, ex := range extraExcludes {
		m.addPattern(ex)
	}
	return m, nil
}

func (m *ignoreMatcher) addPattern(raw string) {
	line := strings.TrimSpace(raw)
	if line == "" || strings.HasPrefix(line, "#") {
		return
	}
	var rule ignoreRule
	if strings.HasPrefix(line, "!") {
		rule.negate = true
		line = strings.TrimPrefix(line, "!")
	}
	if strings.HasSuffix(line, "/") {
		rule.dirOnly = true
		line = strings.TrimSuffix(line, "/")
	}
	if strings.HasPrefix(line, "/") {
		rule.anchored = true
		line = strings.TrimPrefix(line, "/")
	} else if strings.Contains(line, "/") {
		rule.anchored = true
	}
	if line == "" {
		return
	}
	rule.pattern = line
	m.rules = append(m.rules, rule)
}

func (m *ignoreMatcher) Match(relSlash string, isDir bool) bool {
	ignored := false
	base := path.Base(relSlash)
	for _, r := range m.rules {
		if r.dirOnly && !isDir {
			continue
		}
		matched := false
		if r.anchored {
			matched = matchGlob(r.pattern, relSlash)
		} else {
			matched = matchGlob(r.pattern, base) || matchGlob(r.pattern, relSlash)
		}
		if matched {
			ignored = !r.negate
		}
	}
	return ignored
}

func matchGlob(pattern, target string) bool {
	if strings.HasPrefix(pattern, "**/") {
		sub := strings.TrimPrefix(pattern, "**/")
		if ok, _ := path.Match(sub, target); ok {
			return true
		}
		return matchGlob(sub, path.Base(target))
	}
	ok, err := path.Match(pattern, target)
	return err == nil && ok
}

func fileSHA256Hex(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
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
