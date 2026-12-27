package worker

import (
	"net/url"
	"os"
	"path/filepath"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/safefs"
)

// Only managed directories may be probed via an existing parent before
// creation. An explicit path must never fall back to the home/root disk.
func diskSpace(path string, managed bool) model.DiskSpace {
	d := model.DiskSpace{Path: path, Unavailable: true}
	for filepath.IsAbs(path) {
		info, err := os.Stat(path)
		if managed && os.IsNotExist(err) && filepath.Dir(path) != path {
			path = filepath.Dir(path)
			continue
		}
		if err != nil || !info.IsDir() || (!managed && missingDriveMount(path, info)) {
			break
		}
		d.FreeGB, err = safefs.DiskFreeGB(path)
		d.Unavailable = err != nil
		break
	}
	return d
}

func (s *Server) diskSpaces(owner string, query url.Values) []model.DiskSpace {
	var spaces []model.DiskSpace
	for _, raw := range query["root"] {
		if raw == "" {
			continue
		}
		path, err := s.resolveWorkerPath(owner, raw)
		d := model.DiskSpace{Unavailable: true}
		if err == nil {
			d = diskSpace(path, true)
		}
		d.Path = raw
		spaces = append(spaces, d)
	}
	for _, path := range query["disk"] {
		spaces = append(spaces, diskSpace(path, false))
	}
	return spaces
}

// The execution owns its exact work/output paths. Extra paths can represent
// backing storage (e.g. WSL) and need not share a device ID with the files.
func (ex *execution) lowDisk() *model.DiskSpace {
	guard := ex.req.DiskGuard
	if !guard.Enabled {
		return nil
	}
	for _, path := range []string{ex.req.WorkDir, ex.req.OutputDir, ex.tmpDir} {
		if path != "" {
			if d := diskSpace(path, true); guard.Low(d) {
				return &d
			}
		}
	}
	for _, path := range ex.req.ExtraDiskPaths {
		if d := diskSpace(path, false); guard.Low(d) {
			return &d
		}
	}
	return nil
}

// Called under ex.mu. Count writes while space is low so even a slow leak
// trips the guard, but a few log lines from an unrelated job do not.
func (ex *execution) checkDisk(low *model.DiskSpace, group *groupSample) {
	if ex.cmd == nil || ex.cancelled || ex.vramTrip != nil || ex.diskTrip != nil {
		return
	}
	previous := ex.previousWrites
	if !group.ioMissing {
		ex.previousWrites = max(previous, group.writes)
	}
	if low == nil || ex.lowPath != low.Path {
		ex.lowWrites = 0
		ex.lowPath = ""
		if low == nil {
			return
		}
		ex.lowPath = low.Path
	}
	if group.ioMissing || group.writes <= previous {
		return
	}
	ex.lowWrites += group.writes - previous
	if ex.lowWrites >= 16<<20 && killProcessTree(ex.pgid) {
		guard := ex.req.DiskGuard
		ex.diskTrip = &model.DiskTrip{Path: low.Path, FreeGB: low.FreeGB, MinFreeGB: guard.MinFreeGB, PauseBatch: guard.PauseBatch}
	}
}
