//go:build !windows

package worker

import (
	"bufio"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

type cpuSampler struct {
	mu        sync.Mutex
	hasPrev   bool
	prevTotal uint64
	prevIdle  uint64
}

func (c *cpuSampler) Sample() float64 {
	data, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0
	}
	total, idle, ok := parseProcStat(string(data))
	if !ok {
		return 0
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if !c.hasPrev {
		c.hasPrev = true
		c.prevTotal = total
		c.prevIdle = idle
		return 0
	}

	totalDelta := total - c.prevTotal
	idleDelta := idle - c.prevIdle
	c.prevTotal = total
	c.prevIdle = idle

	if totalDelta == 0 {
		return 0
	}
	pct := float64(totalDelta-idleDelta) / float64(totalDelta) * 100.0
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	return math.Round(pct*10) / 10
}

func parseProcStat(content string) (total uint64, idle uint64, ok bool) {
	sc := bufio.NewScanner(strings.NewReader(content))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			return 0, 0, false
		}
		var vals []uint64
		for _, f := range fields[1:] {
			v, err := strconv.ParseUint(f, 10, 64)
			if err != nil {
				return 0, 0, false
			}
			total += v
			vals = append(vals, v)
		}
		idle = vals[3]
		if len(vals) >= 5 {
			idle += vals[4] // iowait
		}
		return total, idle, true
	}
	return 0, 0, false
}

func readMemInfoMB() (usedMB int, totalMB int) {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, 0
	}
	return parseMemInfoMB(string(data))
}

func parseMemInfoMB(content string) (usedMB int, totalMB int) {
	var totalKB, availKB, freeKB, buffersKB, cachedKB uint64
	var hasAvail bool

	sc := bufio.NewScanner(strings.NewReader(content))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		key := strings.TrimSuffix(fields[0], ":")
		val, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch key {
		case "MemTotal":
			totalKB = val
		case "MemAvailable":
			availKB = val
			hasAvail = true
		case "MemFree":
			freeKB = val
		case "Buffers":
			buffersKB = val
		case "Cached":
			cachedKB = val
		}
	}

	if totalKB == 0 {
		return 0, 0
	}
	if !hasAvail {
		availKB = freeKB + buffersKB + cachedKB
	}
	if availKB > totalKB {
		availKB = totalKB
	}
	usedKB := totalKB - availKB
	return int(usedKB / 1024), int(totalKB / 1024)
}

func readDiskGB(dir string) (freeGB float64, totalGB float64) {
	if strings.HasPrefix(dir, "~/") || dir == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			if dir == "~" {
				dir = home
			} else {
				dir = home + dir[1:]
			}
		}
	}
	// Walk up to the nearest existing ancestor so an uncreated work_root still
	// reports the mounted partition it will reside on.
	probe := filepath.Clean(dir)
	for probe != "" && probe != "/" && probe != "." {
		if _, err := os.Stat(probe); err == nil {
			break
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			break
		}
		probe = parent
	}
	var stat syscall.Statfs_t
	if err := syscall.Statfs(probe, &stat); err != nil {
		if home, herr := os.UserHomeDir(); herr != nil || syscall.Statfs(home, &stat) != nil {
			if err := syscall.Statfs("/", &stat); err != nil {
				return 0, 0
			}
		}
	}
	freeBytes := float64(stat.Bavail) * float64(stat.Bsize)
	totalBytes := float64(stat.Blocks) * float64(stat.Bsize)
	const gb = 1024 * 1024 * 1024
	return math.Round((freeBytes/gb)*10) / 10, math.Round((totalBytes/gb)*10) / 10
}

func diskFreeGB(dir string) float64 {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(dir, &stat); err != nil {
		return 0
	}
	freeBytes := float64(stat.Bavail) * float64(stat.Bsize)
	return freeBytes / (1024 * 1024 * 1024)
}

func readOSInfo() string {
	var osRelease, procVer string
	if b, err := os.ReadFile("/etc/os-release"); err == nil {
		osRelease = string(b)
	}
	if b, err := os.ReadFile("/proc/version"); err == nil {
		procVer = string(b)
	}
	return formatOSInfo(osRelease, procVer, runtime.GOOS, runtime.GOARCH)
}

func formatOSInfo(osRelease, procVersion, goos, goarch string) string {
	pretty := ""
	sc := bufio.NewScanner(strings.NewReader(osRelease))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "PRETTY_NAME=") {
			val := strings.TrimPrefix(line, "PRETTY_NAME=")
			pretty = strings.Trim(val, `"'`)
			break
		}
	}
	if pretty == "" {
		pretty = goos
	}
	verLower := strings.ToLower(procVersion)
	if strings.Contains(verLower, "microsoft") || strings.Contains(verLower, "wsl") {
		pretty += " (WSL2)"
	}
	return pretty + " · " + goarch
}
