package model

import (
	"fmt"
	"strings"
)

type DiskGuard struct {
	Enabled    bool `json:"enabled"`
	MinFreeGB  int  `json:"min_free_gb"`
	PauseBatch bool `json:"pause_batch"`
}

// ForNode returns a copy so one node's override cannot affect another.
func (g DiskGuard) ForNode(n *Node) DiskGuard {
	if n.DiskGuardMinFreeGB > 0 {
		g.MinFreeGB = n.DiskGuardMinFreeGB
	}
	return g
}

func (g DiskGuard) Validate() error {
	if g.MinFreeGB < 1 || g.MinFreeGB > 1048576 {
		return fmt.Errorf("disk_guard.min_free_gb must be between 1 and 1048576 GiB")
	}
	return nil
}

func ValidateDiskPaths(paths []string) error {
	if len(paths) > 16 {
		return fmt.Errorf("at most 16 extra disk paths are allowed")
	}
	for _, p := range paths {
		// Validate for the target worker, which may run a different OS.
		if len(p) > 512 || strings.ContainsAny(p, "\x00\r\n") ||
			!(strings.HasPrefix(p, "/") || len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/')) {
			return fmt.Errorf("extra disk paths must be absolute paths on the worker (max 512 bytes)")
		}
	}
	return nil
}

type DiskSpace struct {
	Path        string  `json:"path"`
	FreeGB      float64 `json:"free_gb"`
	Unavailable bool    `json:"unavailable,omitempty"`
	Low         bool    `json:"low,omitempty"` // Set by the controller for the node view.
}

func (g DiskGuard) Low(d DiskSpace) bool {
	return g.Enabled && !d.Unavailable && d.FreeGB < float64(g.MinFreeGB)
}

type DiskTrip struct {
	Path       string  `json:"path"`
	FreeGB     float64 `json:"free_gb"`
	MinFreeGB  int     `json:"min_free_gb"`
	PauseBatch bool    `json:"pause_batch"`
}

func (d DiskTrip) Reason() string {
	return fmt.Sprintf("Disk guard stopped a writing job (%s: %.2f GiB free, minimum %d GiB)", d.Path, d.FreeGB, d.MinFreeGB)
}

func (kind FailureKind) IsGuard() bool {
	return kind == FailureVRAMGuard || kind == FailureDiskGuard
}

func (e WorkerExecSummary) GuardFailure() (FailureKind, string, bool) {
	if d := e.DiskTrip; d != nil {
		return FailureDiskGuard, d.Reason(), d.PauseBatch
	}
	if v := e.VRAMTrip; v != nil {
		return FailureVRAMGuard, v.Reason(), v.PauseBatch
	}
	return "", "", false
}
