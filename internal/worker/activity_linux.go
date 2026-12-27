package worker

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// The launcher (bash, uv, etc.) may sleep while its children do the work.
// Scan once per interval, reading counters only for our own process groups.
func readGroups(groups map[int]*groupSample) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return
	}
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		pgid, err := syscall.Getpgid(pid)
		group := groups[pgid]
		if err != nil || group == nil {
			continue
		}
		data, err := os.ReadFile("/proc/" + entry.Name() + "/stat")
		if err == nil {
			group.addProcess(string(data), pgid)
			if group.trackIO {
				n, ok := processWrites(entry.Name())
				group.writes += n
				group.ioMissing = group.ioMissing || !ok
			}
		}
	}
}

func (g *groupSample) addProcess(stat string, pgid int) {
	// comm can itself contain spaces and parentheses. After it, fields
	// start at state (3), with pgrp (5) and utime/stime (14/15).
	end := strings.LastIndexByte(stat, ')')
	if end < 0 {
		return
	}
	f := strings.Fields(stat[end+1:])
	if len(f) < 13 || f[2] != strconv.Itoa(pgid) || f[0] == "Z" || f[0] == "X" {
		return
	}
	user, err := strconv.ParseUint(f[11], 10, 64)
	system, sysErr := strconv.ParseUint(f[12], 10, 64)
	if err != nil || sysErr != nil {
		return
	}
	g.members++
	g.ticks += user + system
	switch f[0] {
	case "T", "t":
		g.stopped++
	case "D":
		g.blocked = true
	}
}

func processWrites(pid string) (uint64, bool) {
	data, err := os.ReadFile("/proc/" + pid + "/io")
	if err != nil {
		return 0, false
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if v, ok := strings.CutPrefix(line, "write_bytes: "); ok {
			n, err := strconv.ParseUint(v, 10, 64)
			return n, err == nil
		}
	}
	return 0, false
}

// An unmounted /mnt/<drive> may still exist as an empty directory on /.
func missingDriveMount(path string, info os.FileInfo) bool {
	path = filepath.Clean(path)
	if len(path) != len("/mnt/x") || !strings.HasPrefix(path, "/mnt/") {
		return false
	}
	parent, err := os.Stat("/mnt")
	return err != nil || parent.Sys().(*syscall.Stat_t).Dev == info.Sys().(*syscall.Stat_t).Dev
}
