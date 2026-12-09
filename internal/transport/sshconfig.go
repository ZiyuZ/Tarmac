package transport

import (
	"bufio"
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// ListSSHConfigHosts returns concrete Host alias names defined in ~/.ssh/config
// (and any directly included files). It ignores wildcards, negated patterns,
// and never reads keys, passwords, or host details.
func ListSSHConfigHosts() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return []string{}
	}
	sshDir := filepath.Join(home, ".ssh")
	return parseSSHConfigHostNames(filepath.Join(sshDir, "config"), sshDir)
}

func parseSSHConfigHostNames(configPath, sshDir string) []string {
	seen := make(map[string]struct{})
	visitedFiles := make(map[string]struct{})
	var hosts []string

	var visit func(path string, depth int)
	visit = func(path string, depth int) {
		if depth > 4 {
			return
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			abs = path
		}
		if _, ok := visitedFiles[abs]; ok {
			return
		}
		visitedFiles[abs] = struct{}{}

		f, err := os.Open(abs)
		if err != nil {
			return
		}
		defer f.Close()

		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			// Strip inline comments.
			if idx := strings.Index(line, "#"); idx >= 0 {
				line = strings.TrimSpace(line[:idx])
			}
			fields := strings.Fields(line)
			if len(fields) < 2 {
				continue
			}
			keyword := strings.ToLower(fields[0])
			switch keyword {
			case "include":
				for _, pat := range fields[1:] {
					if strings.HasPrefix(pat, "~/") {
						if home, err := os.UserHomeDir(); err == nil {
							pat = filepath.Join(home, pat[2:])
						}
					} else if !filepath.IsAbs(pat) {
						pat = filepath.Join(sshDir, pat)
					}
					matches, err := filepath.Glob(pat)
					if err != nil {
						continue
					}
					for _, m := range matches {
						visit(m, depth+1)
					}
				}
			case "host":
				for _, pat := range fields[1:] {
					if pat == "" || strings.HasPrefix(pat, "!") || strings.ContainsAny(pat, "*?") {
						continue
					}
					if _, ok := seen[pat]; !ok {
						seen[pat] = struct{}{}
						hosts = append(hosts, pat)
					}
				}
			}
		}
	}

	visit(configPath, 0)
	if hosts == nil {
		return []string{}
	}
	return hosts
}

// ResolveSSHConfig runs `ssh -G` to preview the effective user@hostname:port
// resolved by OpenSSH (including ~/.ssh/config). Returns empty string on error.
func ResolveSSHConfig(ctx context.Context, host, user string, port int) string {
	if strings.TrimSpace(host) == "" {
		return ""
	}
	args := []string{"-G"}
	if port > 0 && port != 22 {
		args = append(args, "-p", strconv.Itoa(port))
	}
	target := host
	if user != "" {
		target = user + "@" + host
	}
	args = append(args, target)

	cmd := exec.CommandContext(ctx, "ssh", args...)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return ""
	}

	var effHost, effUser, effPort string
	sc := bufio.NewScanner(&stdout)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		switch strings.ToLower(fields[0]) {
		case "hostname":
			effHost = fields[1]
		case "user":
			effUser = fields[1]
		case "port":
			effPort = fields[1]
		}
	}
	if effHost == "" {
		return ""
	}
	out := effHost
	if effUser != "" {
		out = effUser + "@" + out
	}
	if effPort != "" && effPort != "22" {
		out += ":" + effPort
	}
	return out
}
