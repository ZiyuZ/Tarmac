package worker

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// procTargetsBusy inspects live processes belonging to active executions on Linux
// to detect open files, working directories, or memory-mapped files under targets.
func procTargetsBusy(active []activeExecSnapshot, targets []string) (string, bool) {
	pgidHolders := make(map[int]string)
	pidHolders := make(map[int]string)
	for _, ex := range active {
		if ex.pgid > 0 {
			pgidHolders[ex.pgid] = ex.label()
		}
		if ex.pid > 0 {
			pidHolders[ex.pid] = ex.label()
		}
	}
	if len(pgidHolders) == 0 && len(pidHolders) == 0 {
		return "", false
	}

	entries, err := os.ReadDir("/proc")
	if err != nil {
		return "", false
	}
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		holder, matched := pidHolders[pid]
		if !matched && len(pgidHolders) > 0 {
			if pgid, err := syscall.Getpgid(pid); err == nil {
				holder, matched = pgidHolders[pgid]
			}
		}
		if !matched {
			continue
		}
		procDir := filepath.Join("/proc", entry.Name())
		if procUsesTargets(procDir, targets) {
			return holder, true
		}
	}
	return "", false
}

func procUsesTargets(procDir string, targets []string) bool {
	if cwd, err := os.Readlink(filepath.Join(procDir, "cwd")); err == nil {
		if procPathMatches(cwd, targets) {
			return true
		}
	}
	if fds, err := os.ReadDir(filepath.Join(procDir, "fd")); err == nil {
		for _, fd := range fds {
			if link, err := os.Readlink(filepath.Join(procDir, "fd", fd.Name())); err == nil {
				if procPathMatches(link, targets) {
					return true
				}
			}
		}
	}
	f, err := os.Open(filepath.Join(procDir, "maps"))
	if err != nil {
		return false
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		idx := strings.IndexByte(line, '/')
		if idx < 0 {
			continue
		}
		if procPathMatches(line[idx:], targets) {
			return true
		}
	}
	return false
}

func procPathMatches(raw string, targets []string) bool {
	cleaned := strings.TrimSuffix(strings.TrimSpace(raw), " (deleted)")
	if !strings.HasPrefix(cleaned, "/") {
		return false
	}
	return pathMatchesAny(cleaned, targets)
}
