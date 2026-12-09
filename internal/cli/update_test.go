package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtractTagFromReleaseURL(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"https://github.com/ZiyuZ/Tarmac/releases/tag/v0.1.0", "v0.1.0"},
		{"https://github.com/ZiyuZ/Tarmac/releases/tag/v1.2.3-rc1/", "v1.2.3-rc1"},
		{"https://github.com/ZiyuZ/Tarmac/releases/tag/v0.2.0?foo=bar", "v0.2.0"},
		{"https://github.com/ZiyuZ/Tarmac/releases", ""},
		{"https://github.com/ZiyuZ/Tarmac/releases/latest", ""},
	}
	for _, tc := range cases {
		if got := extractTagFromReleaseURL(tc.in); got != tc.want {
			t.Errorf("extractTagFromReleaseURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestRunUpdateEndToEnd(t *testing.T) {
	newPayload := []byte("#!/bin/sh\necho tarmac-v0.2.0\n")
	sum := sha256.Sum256(newPayload)
	sumHex := hex.EncodeToString(sum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ZiyuZ/Tarmac/releases/latest":
			http.Redirect(w, r, "/ZiyuZ/Tarmac/releases/tag/v0.2.0", http.StatusFound)
		case "/ZiyuZ/Tarmac/releases/download/v0.2.0/checksums.txt":
			fmt.Fprintf(w, "%s  tarmac-linux-amd64\n", sumHex)
			fmt.Fprintf(w, "%s  tarmac-windows-amd64.exe\n", sumHex)
		case "/ZiyuZ/Tarmac/releases/download/v0.2.0/tarmac-linux-amd64",
			"/ZiyuZ/Tarmac/releases/download/v0.2.0/tarmac-windows-amd64.exe":
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(newPayload)))
			_, _ = w.Write(newPayload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	t.Run("check only json", func(t *testing.T) {
		dir := t.TempDir()
		exe := filepath.Join(dir, "tarmac")
		if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
			t.Fatal(err)
		}
		cfg := updateConfig{
			repo:           "ZiyuZ/Tarmac",
			webBase:        srv.URL,
			apiBase:        srv.URL,
			goos:           "linux",
			goarch:         "amd64",
			currentVersion: "v0.1.0",
			httpClient:     srv.Client(),
			resolveExePath: func() (string, error) { return exe, nil },
		}
		var out, errBuf bytes.Buffer
		if err := runUpdate([]string{"--check", "--json"}, &out, &errBuf, cfg); err != nil {
			t.Fatalf("runUpdate --check failed: %v", err)
		}
		var res updateResult
		if err := json.Unmarshal(out.Bytes(), &res); err != nil {
			t.Fatalf("invalid json: %v\n%s", err, out.String())
		}
		if !res.UpdateAvailable || res.Updated || res.TargetVersion != "v0.2.0" {
			t.Fatalf("unexpected check result: %+v", res)
		}
		got, _ := os.ReadFile(exe)
		if string(got) != "old" {
			t.Fatalf("binary modified during --check")
		}
	})

	t.Run("linux self replace", func(t *testing.T) {
		dir := t.TempDir()
		exe := filepath.Join(dir, "tarmac")
		if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
			t.Fatal(err)
		}
		cfg := updateConfig{
			repo:           "ZiyuZ/Tarmac",
			webBase:        srv.URL,
			apiBase:        srv.URL,
			goos:           "linux",
			goarch:         "amd64",
			currentVersion: "v0.1.0",
			httpClient:     srv.Client(),
			resolveExePath: func() (string, error) { return exe, nil },
		}
		var out, errBuf bytes.Buffer
		if err := runUpdate([]string{"--json"}, &out, &errBuf, cfg); err != nil {
			t.Fatalf("runUpdate failed: %v", err)
		}
		var res updateResult
		if err := json.Unmarshal(out.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
		if !res.Updated || res.SHA256 != sumHex {
			t.Fatalf("unexpected result: %+v", res)
		}
		got, _ := os.ReadFile(exe)
		if !bytes.Equal(got, newPayload) {
			t.Fatalf("binary not replaced")
		}
	})

	t.Run("windows rename replace", func(t *testing.T) {
		dir := t.TempDir()
		exe := filepath.Join(dir, "tarmac.exe")
		if err := os.WriteFile(exe, []byte("old-win"), 0o755); err != nil {
			t.Fatal(err)
		}
		cfg := updateConfig{
			repo:           "ZiyuZ/Tarmac",
			webBase:        srv.URL,
			apiBase:        srv.URL,
			goos:           "windows",
			goarch:         "amd64",
			currentVersion: "v0.1.0",
			httpClient:     srv.Client(),
			resolveExePath: func() (string, error) { return exe, nil },
		}
		var out, errBuf bytes.Buffer
		if err := runUpdate(nil, &out, &errBuf, cfg); err != nil {
			t.Fatalf("windows runUpdate failed: %v", err)
		}
		got, _ := os.ReadFile(exe)
		if !bytes.Equal(got, newPayload) {
			t.Fatalf("windows binary not replaced")
		}
		if !strings.Contains(out.String(), "Updated tarmac") {
			t.Fatalf("expected human output, got: %s", out.String())
		}
	})

	t.Run("already up to date skips download", func(t *testing.T) {
		dir := t.TempDir()
		exe := filepath.Join(dir, "tarmac")
		if err := os.WriteFile(exe, []byte("keep"), 0o755); err != nil {
			t.Fatal(err)
		}
		cfg := updateConfig{
			repo:           "ZiyuZ/Tarmac",
			webBase:        srv.URL,
			apiBase:        srv.URL,
			goos:           "linux",
			goarch:         "amd64",
			currentVersion: "v0.2.0",
			httpClient:     srv.Client(),
			resolveExePath: func() (string, error) { return exe, nil },
		}
		var out, errBuf bytes.Buffer
		if err := runUpdate(nil, &out, &errBuf, cfg); err != nil {
			t.Fatalf("runUpdate failed: %v", err)
		}
		got, _ := os.ReadFile(exe)
		if string(got) != "keep" {
			t.Fatalf("expected binary untouched when already up to date")
		}
	})
}

func TestRunUpdateChecksumMismatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/ZiyuZ/Tarmac/releases/latest":
			_, _ = w.Write([]byte(`{"tag_name":"v0.2.0"}`))
		case "/ZiyuZ/Tarmac/releases/download/v0.2.0/checksums.txt":
			_, _ = w.Write([]byte("0000000000000000000000000000000000000000000000000000000000000000  tarmac-linux-amd64\n"))
		case "/ZiyuZ/Tarmac/releases/download/v0.2.0/tarmac-linux-amd64":
			_, _ = w.Write([]byte("corrupted-binary"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	exe := filepath.Join(dir, "tarmac")
	if err := os.WriteFile(exe, []byte("original"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := updateConfig{
		repo:           "ZiyuZ/Tarmac",
		webBase:        srv.URL,
		apiBase:        srv.URL,
		goos:           "linux",
		goarch:         "amd64",
		currentVersion: "v0.1.0",
		httpClient:     srv.Client(),
		resolveExePath: func() (string, error) { return exe, nil },
	}
	var out, errBuf bytes.Buffer
	err := runUpdate(nil, &out, &errBuf, cfg)
	if err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("expected SHA-256 mismatch error, got: %v", err)
	}
	got, _ := os.ReadFile(exe)
	if string(got) != "original" {
		t.Fatalf("original binary must remain intact on checksum mismatch")
	}
}

func TestRunUpdatePrintsRestartHintWhenServiceDetected(t *testing.T) {
	payload := []byte("#!/bin/sh\necho tarmac-v0.2.0\n")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/ZiyuZ/Tarmac/releases/latest":
			_, _ = w.Write([]byte(`{"tag_name":"v0.2.0"}`))
		case "/ZiyuZ/Tarmac/releases/download/v0.2.0/checksums.txt":
			_, _ = w.Write([]byte(hexSum + "  tarmac-linux-amd64\n"))
		case "/ZiyuZ/Tarmac/releases/download/v0.2.0/tarmac-linux-amd64":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	exe := filepath.Join(dir, "tarmac")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := updateConfig{
		repo:           "ZiyuZ/Tarmac",
		webBase:        srv.URL,
		apiBase:        srv.URL,
		goos:           "linux",
		goarch:         "amd64",
		currentVersion: "v0.1.0",
		httpClient:     srv.Client(),
		resolveExePath: func() (string, error) { return exe, nil },
		detectServices: func() []string {
			return []string{"tarmac service restart worker"}
		},
	}
	var out, errBuf bytes.Buffer
	if err := runUpdate(nil, &out, &errBuf, cfg); err != nil {
		t.Fatalf("runUpdate failed: %v", err)
	}
	if !strings.Contains(out.String(), "tarmac service restart worker") {
		t.Fatalf("expected restart hint in output, got:\n%s", out.String())
	}
}
