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
)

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
		httpClient:     &http.Client{Timeout: 5 * time.Minute},
		resolveExePath: resolveSelfBinary,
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
	if runtime.GOOS != "windows" {
		return
	}
	if p, err := resolveSelfBinary(); err == nil && p != "" {
		_ = os.Remove(p + ".old")
	}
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

	current := releaseTag.FindStringSubmatch(cfg.currentVersion)
	if current == nil {
		if !*checkOnly {
			return fmt.Errorf("tarmac %s is a development build, rebuild it from source", cfg.currentVersion)
		}
		if *jsonOut {
			return writeJSON(stdout, updateResult{CurrentVersion: cfg.currentVersion, Skipped: "development_build"})
		}
		fmt.Fprintf(stdout, "Skipping release check for development build %s\n", cfg.currentVersion)
		return nil
	}

	asset, err := releaseAssetName(cfg.goos, cfg.goarch)
	if err != nil {
		return err
	}

	ctx := context.Background()
	tag := strings.TrimSpace(*targetVer)
	if tag == "" {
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
			fmt.Fprintf(stdout, "Update available: %s -> %s (run `tarmac update` to install)\n", cfg.currentVersion, tag)
		} else if order < 0 {
			fmt.Fprintf(stdout, "Installed tarmac %s is newer than %s\n", cfg.currentVersion, tag)
		} else {
			fmt.Fprintf(stdout, "tarmac %s is already up to date (%s)\n", tag, exePath)
		}
		return nil
	}

	if !*jsonOut {
		fmt.Fprintf(stdout, "Downloading tarmac %s (%s)...\n", tag, asset)
	}

	checksumURL := fmt.Sprintf("%s/%s/releases/download/%s/checksums.txt", strings.TrimRight(cfg.webBase, "/"), cfg.repo, tag)
	expectedHash, err := fetchExpectedChecksum(ctx, cfg, checksumURL, asset)
	if err != nil {
		return fmt.Errorf("fetch checksums for %s: %w", tag, err)
	}

	assetURL := fmt.Sprintf("%s/%s/releases/download/%s/%s", strings.TrimRight(cfg.webBase, "/"), cfg.repo, tag, asset)
	tmpPath, actualHash, err := downloadReleaseBinary(ctx, cfg, assetURL, filepath.Dir(exePath))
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
	if err := replaceExecutable(tmpPath, exePath, cfg.goos); err != nil {
		if errors.Is(err, os.ErrPermission) {
			return fmt.Errorf("permission denied replacing %s: %w", exePath, err)
		}
		return fmt.Errorf("replace executable %s: %w", exePath, err)
	}
	tmpPath = ""

	res.Updated = true
	res.SHA256 = actualHash
	if cfg.detectServices != nil {
		res.RestartHints = cfg.detectServices()
	}
	if *jsonOut {
		return writeJSON(stdout, res)
	}
	fmt.Fprintf(stdout, "Updated tarmac %s -> %s (%s)\n", cfg.currentVersion, tag, exePath)
	for _, cmd := range res.RestartHints {
		fmt.Fprintf(stdout, "  restart service: %s\n", cmd)
	}
	return nil
}

func releaseAssetName(goos, goarch string) (string, error) {
	switch goos {
	case "linux":
		if goarch == "amd64" || goarch == "arm64" {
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
	latestURL := fmt.Sprintf("%s/%s/releases/latest", strings.TrimRight(cfg.webBase, "/"), cfg.repo)
	if req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestURL, nil); err == nil {
		req.Header.Set("User-Agent", "tarmac/"+cfg.currentVersion)
		noRedirect := *cfg.httpClient
		noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		if resp, err := noRedirect.Do(req); err == nil {
			_ = resp.Body.Close()
			if tag := extractTagFromReleaseURL(resp.Header.Get("Location")); tag != "" {
				return tag, nil
			}
		}
	}
	apiURL := fmt.Sprintf("%s/repos/%s/releases/latest", strings.TrimRight(cfg.apiBase, "/"), cfg.repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "tarmac/"+cfg.currentVersion)
	resp, err := cfg.httpClient.Do(req)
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
		if filepath.Base(strings.TrimPrefix(fields[1], "*")) == asset {
			return strings.ToLower(fields[0]), nil
		}
	}
	if err := scanner.Err(); err != nil {
		return "", err
	}
	return "", fmt.Errorf("checksum for %s not found in checksums.txt", asset)
}

func downloadReleaseBinary(ctx context.Context, cfg updateConfig, assetURL, destDir string) (string, string, error) {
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
	if _, err := io.Copy(io.MultiWriter(tmpFile, hasher), resp.Body); err != nil {
		return "", "", fmt.Errorf("download interrupted: %w", err)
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
			_ = os.Rename(oldPath, exePath)
			return err
		}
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
