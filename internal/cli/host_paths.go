package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// checkCommandHostPaths rejects user home or machine-specific mount paths in
// job commands unless the caller explicitly opts in with --allow-host-paths.
func checkCommandHostPaths(command []string, allowHostPaths bool) error {
	if allowHostPaths {
		return nil
	}
	home, _ := os.UserHomeDir()
	home = cleanHomeDir(home)
	for _, arg := range command {
		if bad := findHostPathInArg(arg, home); bad != "" {
			return fmt.Errorf(
				"command contains host-specific path %q; hardcoding user home or mount paths breaks portability across nodes. Use Tarmac SDK (job.output_dir / resources.path / job.dep_output), TARMAC_* env vars, or register/promote the path with tarmac resource",
				bad,
			)
		}
	}
	return nil
}

func cleanHomeDir(home string) string {
	home = strings.TrimSpace(home)
	if home == "" {
		return ""
	}
	home = filepath.ToSlash(filepath.Clean(home))
	if home == "/" || home == "." {
		return ""
	}
	return strings.TrimRight(home, "/")
}

func findHostPathInArg(arg, home string) string {
	// Check both the full argument (handles spaces in paths like "/home/user/my data")
	// and whitespace-delimited tokens (handles single-string shell commands).
	if bad := matchHostPathCandidate(arg, home); bad != "" {
		return bad
	}
	if strings.ContainsAny(arg, " \t\r\n") {
		for _, tok := range strings.Fields(arg) {
			if bad := matchHostPathCandidate(tok, home); bad != "" {
				return bad
			}
		}
	}
	return ""
}

func matchHostPathCandidate(raw, home string) string {
	s := strings.Trim(raw, "\"'`,;()[]")
	if s == "" {
		return ""
	}
	if _, rhs, ok := strings.Cut(s, "="); ok && strings.HasPrefix(s, "-") {
		s = strings.Trim(rhs, "\"'`")
	}
	if s == "" {
		return ""
	}
	// Ignore URLs such as https://... or file:///... only if not file:// home.
	if strings.Contains(s, "://") {
		return ""
	}
	norm := strings.ReplaceAll(s, "\\", "/")
	if isHostPath(norm, home) {
		return s
	}
	return ""
}

func isHostPath(p, home string) bool {
	if strings.HasPrefix(p, "~/") {
		return true
	}
	for _, prefix := range []string{"/home/", "/Users/", "/mnt/"} {
		if strings.HasPrefix(p, prefix) && len(p) > len(prefix) {
			return true
		}
	}
	// Windows user profiles such as C:/Users/name/...
	if len(p) >= 9 && ((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z')) && p[1] == ':' && strings.HasPrefix(strings.ToLower(p[2:]), "/users/") {
		return true
	}
	if home != "" && (p == home || strings.HasPrefix(p, home+"/")) {
		return true
	}
	return false
}
