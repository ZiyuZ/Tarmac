package worker

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

type activeExecSnapshot struct {
	owner string
	pid   int
	pgid  int
	req   model.WorkerExecRequest
}

func (e activeExecSnapshot) label() string {
	if e.req.JobID != "" {
		return e.req.JobID
	}
	if e.req.ExecutionID != "" {
		return e.req.ExecutionID
	}
	return "active job"
}

// resourceBusy reports whether any active execution for owner is using targetPath.
// scopeRoot bounds ancestor matching (e.g. a command referencing a resource directory
// protects files inside it, while unrelated ancestors like $HOME do not).
func (s *Server) resourceBusy(owner, targetPath, scopeRoot string) (string, bool) {
	targets := canonicalPaths(targetPath)
	if len(targets) == 0 {
		return "", false
	}
	scopeRoots := canonicalPaths(scopeRoot)

	s.mu.RLock()
	active := make([]activeExecSnapshot, 0, len(s.execs))
	for _, ex := range s.execs {
		ex.mu.Lock()
		if !ex.done && ex.owner == owner {
			envCopy := make(map[string]string, len(ex.req.Env))
			for k, v := range ex.req.Env {
				envCopy[k] = v
			}
			cmdCopy := append([]string(nil), ex.req.Command...)
			reqCopy := ex.req
			reqCopy.Env = envCopy
			reqCopy.Command = cmdCopy
			active = append(active, activeExecSnapshot{
				owner: ex.owner,
				pid:   ex.pid,
				pgid:  ex.pgid,
				req:   reqCopy,
			})
		}
		ex.mu.Unlock()
	}
	s.mu.RUnlock()

	if len(active) == 0 {
		return "", false
	}

	// Layer 1: inspect explicit path references in command, user env, and job dirs
	// (covers queued executions and jobs between epochs).
	for _, ex := range active {
		if s.execReferencesTarget(ex, targets, scopeRoots) {
			return ex.label(), true
		}
	}

	// Layer 2: inspect live OS process state (cwd, open fds, memory-mapped files).
	return procTargetsBusy(active, targets)
}

func (s *Server) execReferencesTarget(ex activeExecSnapshot, targets, scopeRoots []string) bool {
	for _, dir := range []string{ex.req.WorkDir, ex.req.OutputDir, ex.req.ArtifactsDir} {
		if dir == "" {
			continue
		}
		for _, cand := range canonicalPaths(dir) {
			if pathMatchesTarget(cand, targets, scopeRoots) {
				return true
			}
		}
	}

	projDir := ex.req.Env["TARMAC_PROJECT_RESOURCES_DIR"]
	sharedDir := ex.req.Env["TARMAC_RESOURCES_DIR"]
	if projDir == "" || sharedDir == "" {
		if base, err := s.resourcePath(ex.owner, ex.req.ResourceRoot); err == nil {
			if sharedDir == "" {
				sharedDir = filepath.Join(base, "shared")
			}
			if projDir == "" && ex.req.Project != "" && model.ValidProjectName(ex.req.Project) {
				projDir = filepath.Join(base, "projects", ex.req.Project)
			}
		}
	}

	checkText := func(raw string) bool {
		if raw == "" {
			return false
		}
		expanded := expandResourceVars(raw, projDir, sharedDir)
		return textMatchesTarget(expanded, targets, scopeRoots)
	}

	for _, arg := range ex.req.Command {
		if checkText(arg) {
			return true
		}
	}
	for k, v := range ex.req.Env {
		switch k {
		case "TARMAC_RESOURCES", "TARMAC_PROJECT_RESOURCES_DIR", "TARMAC_RESOURCES_DIR":
			continue
		}
		if checkText(v) {
			return true
		}
	}
	return false
}

func canonicalPaths(p string) []string {
	if p == "" {
		return nil
	}
	cleaned := filepath.Clean(p)
	out := []string{cleaned}
	if resolved, err := filepath.EvalSymlinks(cleaned); err == nil {
		resolved = filepath.Clean(resolved)
		if resolved != cleaned {
			out = append(out, resolved)
		}
	}
	return out
}

// pathWithinOrEqual reports whether path equals target or lies beneath target.
func pathWithinOrEqual(path, target string) bool {
	path = filepath.Clean(path)
	target = filepath.Clean(target)
	if path == target {
		return true
	}
	if target == "/" {
		return strings.HasPrefix(path, "/")
	}
	return strings.HasPrefix(path, target+string(filepath.Separator))
}

func pathMatchesAny(path string, targets []string) bool {
	for _, target := range targets {
		if pathWithinOrEqual(path, target) {
			return true
		}
	}
	return false
}

// pathMatchesTarget checks whether candidate references target or a descendant of
// target, or references an ancestor of target that itself lies inside scopeRoots.
func pathMatchesTarget(candidate string, targets, scopeRoots []string) bool {
	candidate = filepath.Clean(candidate)
	if candidate == "/" || !filepath.IsAbs(candidate) {
		return false
	}
	for _, target := range targets {
		if pathWithinOrEqual(candidate, target) {
			return true
		}
		if len(scopeRoots) > 0 && pathWithinOrEqual(target, candidate) && pathMatchesAny(candidate, scopeRoots) {
			return true
		}
	}
	return false
}

func expandResourceVars(s, projDir, sharedDir string) string {
	if !strings.ContainsRune(s, '$') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] == '$' {
			if rep, n, ok := matchResourceVar(s[i:], projDir, sharedDir); ok {
				b.WriteString(rep)
				i += n
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func matchResourceVar(s, projDir, sharedDir string) (string, int, bool) {
	type spec struct {
		name string
		val  string
	}
	specs := []spec{
		{"TARMAC_PROJECT_RESOURCES_DIR", projDir},
		{"TARMAC_RESOURCES_DIR", sharedDir},
	}
	for _, sp := range specs {
		if sp.val == "" {
			continue
		}
		braced := "${" + sp.name + "}"
		if strings.HasPrefix(s, braced) {
			return sp.val, len(braced), true
		}
		bare := "$" + sp.name
		if strings.HasPrefix(s, bare) {
			end := len(bare)
			if end == len(s) || !isVarChar(s[end]) {
				return sp.val, end, true
			}
		}
	}
	return "", 0, false
}

func isVarChar(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
}

func textMatchesTarget(text string, targets, scopeRoots []string) bool {
	if !strings.ContainsRune(text, '/') {
		return false
	}
	seen := make(map[string]struct{})
	checkCandidate := func(raw string) bool {
		raw = strings.TrimSpace(raw)
		if !strings.HasPrefix(raw, "/") || raw == "/" {
			return false
		}
		cleaned := filepath.Clean(raw)
		if cleaned == "/" {
			return false
		}
		if _, ok := seen[cleaned]; ok {
			return false
		}
		seen[cleaned] = struct{}{}
		if pathMatchesTarget(cleaned, targets, scopeRoots) {
			return true
		}
		if resolved, err := filepath.EvalSymlinks(cleaned); err == nil {
			resolved = filepath.Clean(resolved)
			if resolved != cleaned && pathMatchesTarget(resolved, targets, scopeRoots) {
				return true
			}
		}
		return false
	}

	// 1. Direct path argument or --flag=/path with possible spaces.
	if checkCandidate(text) {
		return true
	}
	if _, rhs, ok := strings.Cut(text, "="); ok && checkCandidate(rhs) {
		return true
	}

	// 2. Quoted substrings inside shell commands (preserves spaces in paths).
	for _, quote := range []byte{'"', '\''} {
		rest := text
		for {
			start := strings.IndexByte(rest, quote)
			if start < 0 {
				break
			}
			rest = rest[start+1:]
			end := strings.IndexByte(rest, quote)
			if end < 0 {
				break
			}
			seg := rest[:end]
			if checkCandidate(seg) {
				return true
			}
			if _, rhs, ok := strings.Cut(seg, "="); ok && checkCandidate(rhs) {
				return true
			}
			rest = rest[end+1:]
		}
	}

	// 3. Delimiter-split tokens (whitespace, quotes, shell punctuation, PATH-style colons).
	tokens := strings.FieldsFunc(text, func(r rune) bool {
		switch r {
		case ' ', '\t', '\n', '\r', '"', '\'', '=', ':', ',', ';', '(', ')', '[', ']', '{', '}', '<', '>':
			return true
		default:
			return false
		}
	})
	for _, tok := range tokens {
		if checkCandidate(tok) {
			return true
		}
	}
	return false
}

func resourceBusyError(holder string) error {
	if holder == "" || holder == "active job" {
		return fmt.Errorf("%w: resource is in use by an active job", model.ErrConflict)
	}
	return fmt.Errorf("%w: resource is in use by active job %s", model.ErrConflict, holder)
}
