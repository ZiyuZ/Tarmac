package cli

import (
	"bufio"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/mattn/go-isatty"
)

// Only final release tags participate in updates. Git describe output such as
// v0.6.1-4-gf73d880 would otherwise sort as a prerelease of v0.6.1.
var releaseTag = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

const (
	defaultReleaseRepo   = "ZiyuZ/Tarmac"
	defaultGitHubWebBase = "https://github.com"
	defaultGitHubAPIBase = "https://api.github.com"
)

type updateConfig struct {
	repo           string
	webBase        string
	apiBase        string
	goos           string
	goarch         string
	currentVersion string
	httpClient     *http.Client
	resolveExePath func() (string, error)
	detectServices func() []string
}

func defaultUpdateConfig() updateConfig {
	return updateConfig{
		repo:           defaultReleaseRepo,
		webBase:        defaultGitHubWebBase,
		apiBase:        defaultGitHubAPIBase,
		goos:           runtime.GOOS,
		goarch:         runtime.GOARCH,
		currentVersion: Version,
		httpClient: &http.Client{
			Timeout: 5 * time.Minute,
		},
		resolveExePath: func() (string, error) {
			p, err := os.Executable()
			if err != nil {
				return "", err
			}
			if resolved, err := filepath.EvalSymlinks(p); err == nil {
				return resolved, nil
			}
			return p, nil
		},
		detectServices: detectInstalledServices,
	}
}

type updateResult struct {
	CurrentVersion  string   `json:"current_version"`
	TargetVersion   string   `json:"target_version"`
	UpdateAvailable bool     `json:"update_available"`
	Updated         bool     `json:"updated"`
	Skipped         string   `json:"skipped,omitempty"`
	Asset           string   `json:"asset,omitempty"`
	SHA256          string   `json:"sha256,omitempty"`
	BinaryPath      string   `json:"binary_path,omitempty"`
	RestartHints    []string `json:"restart_hints,omitempty"`
}

func cleanupOldExecutable() {
	p, err := os.Executable()
	if err != nil || p == "" {
		return
	}
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		p = resolved
	}
	_ = os.Remove(p + ".old")
}

func cmdUpdate(args []string, stdout, stderr io.Writer) error {
	return runUpdate(args, stdout, stderr, defaultUpdateConfig())
}

func runUpdate(args []string, stdout, stderr io.Writer, cfg updateConfig) error {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	fs.SetOutput(stderr)
	checkOnly := fs.Bool("check", false, "Check for updates without installing")
	fs.BoolVar(checkOnly, "c", false, "Shorthand for --check")
	targetVer := fs.String("version", "", "Select a release tag (vX.Y.Z). Downgrades are blocked")
	force := fs.Bool("force", false, "Allow reinstalling the same release")
	fs.BoolVar(force, "f", false, "Shorthand for --force")
	jsonOut := fs.Bool("json", false, "Output JSON")
	fs.BoolVar(jsonOut, "j", false, "Shorthand for --json")
	if err := fs.Parse(args); err != nil {
		return err
	}

	ui := newTermUI(stdout, !*jsonOut)
	current := releaseTag.FindStringSubmatch(cfg.currentVersion)
	if current == nil {
		if !*checkOnly {
			return fmt.Errorf("tarmac %s is a development build, rebuild it from source", cfg.currentVersion)
		}
		if *jsonOut {
			return writeJSON(stdout, updateResult{CurrentVersion: cfg.currentVersion, Skipped: "development_build"})
		}
		ui.info("Skipping release check for development build %s", ui.dim(cfg.currentVersion))
		return nil
	}

	asset, err := releaseAssetName(cfg.goos, cfg.goarch)
	if err != nil {
		return err
	}

	ctx := context.Background()

	tag := strings.TrimSpace(*targetVer)
	if tag == "" {
		if !*jsonOut {
			ui.step("Checking latest release for %s...", cfg.repo)
		}
		tag, err = resolveLatestTag(ctx, cfg)
		if err != nil {
			return err
		}
	} else if tag[0] >= '0' && tag[0] <= '9' {
		tag = "v" + tag
	}
	target := releaseTag.FindStringSubmatch(tag)
	if target == nil {
		return fmt.Errorf("expected a release tag vX.Y.Z, got %q", tag)
	}
	// Canonical decimal components sort by width, then lexically.
	order := slices.CompareFunc(target[1:], current[1:], func(a, b string) int {
		return cmp.Or(cmp.Compare(len(a), len(b)), strings.Compare(a, b))
	})
	if order < 0 && !*checkOnly && (*force || *targetVer != "") {
		return fmt.Errorf("refusing to downgrade tarmac from %s to %s", cfg.currentVersion, tag)
	}

	exePath, err := cfg.resolveExePath()
	if err != nil {
		return fmt.Errorf("locate current executable: %w", err)
	}

	res := updateResult{
		CurrentVersion:  cfg.currentVersion,
		TargetVersion:   tag,
		UpdateAvailable: order > 0,
		Asset:           asset,
		BinaryPath:      exePath,
	}

	if *checkOnly || order < 0 || (order == 0 && !*force) {
		if *jsonOut {
			return writeJSON(stdout, res)
		}
		if res.UpdateAvailable {
			ui.info("Update available: %s -> %s", ui.dim(cfg.currentVersion), ui.boldGreen(tag))
			ui.muted("Run `tarmac update` to install.")
		} else if order < 0 {
			ui.info("Installed tarmac %s is newer than %s", ui.bold(cfg.currentVersion), ui.dim(tag))
		} else {
			ui.ok("tarmac %s is already up to date (%s)", ui.bold(tag), ui.dim(exePath))
		}
		return nil
	}

	if !*jsonOut {
		if res.UpdateAvailable {
			ui.info("Updating tarmac %s -> %s (%s)", ui.dim(cfg.currentVersion), ui.boldCyan(tag), ui.dim(asset))
		} else {
			ui.info("Reinstalling tarmac %s (%s)", ui.boldCyan(tag), ui.dim(asset))
		}
	}

	checksumURL := fmt.Sprintf("%s/%s/releases/download/%s/checksums.txt", strings.TrimRight(cfg.webBase, "/"), cfg.repo, tag)
	expectedHash, err := fetchExpectedChecksum(ctx, cfg, checksumURL, asset)
	if err != nil {
		return fmt.Errorf("fetch checksums for %s: %w", tag, err)
	}

	assetURL := fmt.Sprintf("%s/%s/releases/download/%s/%s", strings.TrimRight(cfg.webBase, "/"), cfg.repo, tag, asset)
	tmpPath, actualHash, err := downloadReleaseBinary(ctx, cfg, assetURL, filepath.Dir(exePath), ui, !*jsonOut)
	if err != nil {
		return err
	}
	defer func() {
		if tmpPath != "" {
			_ = os.Remove(tmpPath)
		}
	}()

	if !strings.EqualFold(actualHash, expectedHash) {
		return fmt.Errorf("SHA-256 mismatch for %s: expected %s, got %s", asset, expectedHash, actualHash)
	}
	if !*jsonOut {
		shortHash := actualHash
		if len(shortHash) > 12 {
			shortHash = shortHash[:12] + "..."
		}
		ui.ok("Verified SHA-256 (%s)", ui.dim(shortHash))
	}

	if err := replaceExecutable(tmpPath, exePath, cfg.goos); err != nil {
		if errors.Is(err, os.ErrPermission) {
			return fmt.Errorf("permission denied replacing %s: %w (try running with elevated permissions or reinstall to a user-writable directory)", exePath, err)
		}
		return fmt.Errorf("replace executable %s: %w", exePath, err)
	}
	tmpPath = "" // moved into place

	res.Updated = true
	res.SHA256 = actualHash
	if cfg.detectServices != nil {
		res.RestartHints = cfg.detectServices()
	}

	if *jsonOut {
		return writeJSON(stdout, res)
	}

	ui.ok("Updated tarmac %s -> %s (%s)", ui.dim(cfg.currentVersion), ui.boldGreen(tag), ui.dim(exePath))
	if cfg.goos == "windows" {
		ui.muted("Previous binary renamed to .old and will be removed automatically on next run.")
	}
	if len(res.RestartHints) > 0 {
		ui.step("Detected registered service(s); restart to apply the update:")
		for _, cmd := range res.RestartHints {
			fmt.Fprintf(stdout, "  %s\n", cmd)
		}
	}
	return nil
}

func releaseAssetName(goos, goarch string) (string, error) {
	switch goos {
	case "linux":
		switch goarch {
		case "amd64", "arm64":
			return fmt.Sprintf("tarmac-linux-%s", goarch), nil
		}
	case "windows":
		if goarch == "amd64" {
			return "tarmac-windows-amd64.exe", nil
		}
	}
	return "", fmt.Errorf("unsupported platform %s/%s (supported: linux/amd64, linux/arm64, windows/amd64)", goos, goarch)
}

func resolveLatestTag(ctx context.Context, cfg updateConfig) (string, error) {
	// Strategy 1: follow /releases/latest redirect (avoids GitHub API rate limits).
	latestURL := fmt.Sprintf("%s/%s/releases/latest", strings.TrimRight(cfg.webBase, "/"), cfg.repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestURL, nil)
	if err == nil {
		req.Header.Set("User-Agent", "tarmac/"+cfg.currentVersion)
		// Stop at the first redirect so we don't download the entire HTML page.
		noRedirectClient := *cfg.httpClient
		noRedirectClient.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		}
		resp, err := noRedirectClient.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if loc := resp.Header.Get("Location"); loc != "" {
				if tag := extractTagFromReleaseURL(loc); tag != "" {
					return tag, nil
				}
			}
		}
	}

	// Strategy 2: GitHub REST API fallback.
	apiURL := fmt.Sprintf("%s/repos/%s/releases/latest", strings.TrimRight(cfg.apiBase, "/"), cfg.repo)
	apiReq, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return "", fmt.Errorf("build release check request: %w", err)
	}
	apiReq.Header.Set("Accept", "application/vnd.github+json")
	apiReq.Header.Set("User-Agent", "tarmac/"+cfg.currentVersion)

	resp, err := cfg.httpClient.Do(apiReq)
	if err != nil {
		return "", fmt.Errorf("query latest release: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("failed to resolve latest release for %s (HTTP %d)", cfg.repo, resp.StatusCode)
	}
	var payload struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return "", fmt.Errorf("decode latest release response: %w", err)
	}
	if strings.TrimSpace(payload.TagName) == "" {
		return "", fmt.Errorf("no published release found for %s", cfg.repo)
	}
	return strings.TrimSpace(payload.TagName), nil
}

func extractTagFromReleaseURL(rawURL string) string {
	clean := strings.TrimSpace(rawURL)
	if idx := strings.IndexAny(clean, "?#"); idx >= 0 {
		clean = clean[:idx]
	}
	clean = strings.TrimRight(clean, "/")
	const marker = "/releases/tag/"
	idx := strings.Index(clean, marker)
	if idx < 0 {
		return ""
	}
	tag := clean[idx+len(marker):]
	if tag == "" || strings.Contains(tag, "/") {
		return ""
	}
	return tag
}

func fetchExpectedChecksum(ctx context.Context, cfg updateConfig, checksumURL, asset string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, checksumURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "tarmac/"+cfg.currentVersion)
	resp, err := cfg.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d from %s", resp.StatusCode, checksumURL)
	}
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		name = filepath.Base(name)
		if name == asset {
			return strings.ToLower(fields[0]), nil
		}
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	return "", fmt.Errorf("checksum for %s not found in checksums.txt", asset)
}

func downloadReleaseBinary(ctx context.Context, cfg updateConfig, assetURL, destDir string, ui *termUI, showProgress bool) (string, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, assetURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", "tarmac/"+cfg.currentVersion)
	resp, err := cfg.httpClient.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("download binary: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("download failed: HTTP %d from %s", resp.StatusCode, assetURL)
	}

	tmpFile, err := os.CreateTemp(destDir, ".tarmac-update-*")
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return "", "", fmt.Errorf("permission denied writing to %s: %w", destDir, err)
		}
		return "", "", fmt.Errorf("create temp file in %s: %w", destDir, err)
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		_ = tmpFile.Close()
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	hasher := sha256.New()
	var dst io.Writer = io.MultiWriter(tmpFile, hasher)

	var pw *progressWriter
	if showProgress {
		pw = newProgressWriter(ui, resp.ContentLength)
		dst = io.MultiWriter(dst, pw)
	}

	if _, err := io.Copy(dst, resp.Body); err != nil {
		if pw != nil {
			pw.finish(false)
		}
		return "", "", fmt.Errorf("download interrupted: %w", err)
	}
	if pw != nil {
		pw.finish(true)
	}

	if err := tmpFile.Close(); err != nil {
		return "", "", fmt.Errorf("flush temp binary: %w", err)
	}
	cleanup = false
	return tmpPath, hex.EncodeToString(hasher.Sum(nil)), nil
}

func replaceExecutable(tmpPath, exePath, goos string) error {
	if goos == "windows" {
		oldPath := exePath + ".old"
		_ = os.Remove(oldPath)
		if err := os.Rename(exePath, oldPath); err != nil {
			return err
		}
		if err := os.Rename(tmpPath, exePath); err != nil {
			// Best-effort rollback so the user is never left without a binary.
			_ = os.Rename(oldPath, exePath)
			return err
		}
		// Will likely fail on Windows while the current process is still exiting;
		// cleanupOldExecutable() removes it on the next invocation.
		_ = os.Remove(oldPath)
		return nil
	}

	perm := os.FileMode(0o755)
	if st, err := os.Stat(exePath); err == nil {
		perm = st.Mode().Perm()
		if perm&0o111 == 0 {
			perm |= 0o755
		}
	}
	if err := os.Chmod(tmpPath, perm); err != nil {
		return err
	}
	return os.Rename(tmpPath, exePath)
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// termUI provides lightweight, zero-dependency ANSI terminal output that
// degrades cleanly when redirected or when NO_COLOR is set.
type termUI struct {
	w     io.Writer
	tty   bool
	color bool
}

func newTermUI(w io.Writer, allowANSI bool) *termUI {
	tty := false
	if allowANSI {
		if f, ok := w.(*os.File); ok {
			fd := f.Fd()
			tty = isatty.IsTerminal(fd) || isatty.IsCygwinTerminal(fd)
		}
	}
	color := tty && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
	return &termUI{w: w, tty: tty, color: color}
}

func (u *termUI) style(code, s string) string {
	if !u.color {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func (u *termUI) bold(s string) string      { return u.style("1", s) }
func (u *termUI) dim(s string) string       { return u.style("2", s) }
func (u *termUI) boldGreen(s string) string { return u.style("1;32", s) }
func (u *termUI) boldCyan(s string) string  { return u.style("1;36", s) }

func (u *termUI) step(format string, args ...any) {
	prefix := "->"
	if u.color {
		prefix = u.style("36", "→")
	}
	fmt.Fprintf(u.w, "  %s %s\n", prefix, fmt.Sprintf(format, args...))
}

func (u *termUI) info(format string, args ...any) {
	prefix := "::"
	if u.color {
		prefix = u.style("1;36", "•")
	}
	fmt.Fprintf(u.w, "  %s %s\n", prefix, fmt.Sprintf(format, args...))
}

func (u *termUI) ok(format string, args ...any) {
	prefix := "ok"
	if u.color {
		prefix = u.style("1;32", "✓")
	}
	fmt.Fprintf(u.w, "  %s %s\n", prefix, fmt.Sprintf(format, args...))
}

func (u *termUI) muted(format string, args ...any) {
	fmt.Fprintf(u.w, "    %s\n", u.dim(fmt.Sprintf(format, args...)))
}

type progressWriter struct {
	ui         *termUI
	total      int64
	written    int64
	startedAt  time.Time
	lastRender time.Time
}

func newProgressWriter(ui *termUI, total int64) *progressWriter {
	return &progressWriter{
		ui:        ui,
		total:     total,
		startedAt: time.Now(),
	}
}

func (p *progressWriter) Write(b []byte) (int, error) {
	n := len(b)
	p.written += int64(n)
	if p.ui.tty && time.Since(p.lastRender) >= 60*time.Millisecond {
		p.render()
		p.lastRender = time.Now()
	}
	return n, nil
}

func (p *progressWriter) render() {
	elapsed := time.Since(p.startedAt).Seconds()
	var speed float64
	if elapsed > 0.05 {
		speed = float64(p.written) / elapsed
	}
	if p.total > 0 {
		pct := float64(p.written) / float64(p.total)
		if pct > 1 {
			pct = 1
		}
		const width = 24
		filled := int(pct * width)
		bar := strings.Repeat("█", filled) + strings.Repeat("░", width-filled)
		if p.ui.color {
			bar = "\x1b[36m" + strings.Repeat("█", filled) + "\x1b[2m" + strings.Repeat("░", width-filled) + "\x1b[0m"
		}
		fmt.Fprintf(p.ui.w, "\r  Downloading [%s] %s / %s (%3.0f%%) %s/s   ",
			bar, formatBytes(p.written), formatBytes(p.total), pct*100, formatBytes(int64(speed)))
	} else {
		fmt.Fprintf(p.ui.w, "\r  Downloading %s (%s/s)   ",
			formatBytes(p.written), formatBytes(int64(speed)))
	}
}

func (p *progressWriter) finish(ok bool) {
	if p.ui.tty {
		if ok {
			p.render()
		}
		fmt.Fprint(p.ui.w, "\n")
	} else if ok {
		fmt.Fprintf(p.ui.w, "  Downloaded %s\n", formatBytes(p.written))
	}
}

func formatBytes(n int64) string {
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case n >= gb:
		return fmt.Sprintf("%.2f GB", float64(n)/float64(gb))
	case n >= mb:
		return fmt.Sprintf("%.1f MB", float64(n)/float64(mb))
	case n >= kb:
		return fmt.Sprintf("%.0f KB", float64(n)/float64(kb))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
