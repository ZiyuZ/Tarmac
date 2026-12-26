package model

import "fmt"

// VRAMGuard is captured at dispatch, like the write restriction policy.
type VRAMGuard struct {
	Enabled    bool `json:"enabled"`
	Percent    int  `json:"percent"`
	Seconds    int  `json:"seconds"`
	PauseBatch bool `json:"pause_batch"`
}

func (g VRAMGuard) Reached(used, total int) bool {
	return total > 0 && used > 0 && used <= total && int64(used)*100 >= int64(total)*int64(g.Percent)
}

func (g VRAMGuard) Validate() error {
	if g.Percent < 1 || g.Percent > 100 || g.Seconds < 5 || g.Seconds > 3600 {
		return fmt.Errorf("vram_guard requires percent between 1 and 100 and seconds between 5 and 3600")
	}
	return nil
}

type VRAMTrip struct {
	GPU        int  `json:"gpu"`
	UsedMB     int  `json:"used_mb"`
	TotalMB    int  `json:"total_mb"`
	Percent    int  `json:"percent"`
	Seconds    int  `json:"seconds"`
	PauseBatch bool `json:"pause_batch"`
}

func (v VRAMTrip) Reason() string {
	return fmt.Sprintf("VRAM guard stopped job on GPU %d (device usage %d/%d MiB, at least %d%% for %d s)", v.GPU, v.UsedMB, v.TotalMB, v.Percent, v.Seconds)
}
