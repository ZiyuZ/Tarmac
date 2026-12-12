package gpu

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// DefaultExternalBusyThresholdMB is the initial fixed limit and fallback for unknown capacity.
const DefaultExternalBusyThresholdMB = 1024

// DefaultExternalBusyPercent applies independently to each device.
const DefaultExternalBusyPercent = 50

// ExternallyBusy uses total reported usage as a proxy on unassigned devices.
// A positive percentage takes priority over the fixed limit. If the driver
// cannot report capacity, use the fixed limit. Two zeros disable the filter.
func ExternallyBusy(g model.GPUInfo, percent, thresholdMB int) bool {
	if g.AssignedJobID != "" {
		return false
	}
	if percent > 0 && g.MemoryTotalMB > 0 {
		return int64(g.MemoryUsedMB)*100 > int64(g.MemoryTotalMB)*int64(percent)
	}
	return thresholdMB > 0 && g.MemoryUsedMB > thresholdMB
}

// Detector queries GPU state via nvidia-smi without CGO.
type Detector struct {
	NvidiaSMI               string
	ExternalBusyThresholdMB int
	Timeout                 time.Duration
}

// NewDetector creates a Detector with sensible defaults.
func NewDetector(nvidiaSMI string, thresholdMB int) *Detector {
	if nvidiaSMI == "" {
		nvidiaSMI = "nvidia-smi"
	}
	return &Detector{
		NvidiaSMI:               nvidiaSMI,
		ExternalBusyThresholdMB: thresholdMB,
		Timeout:                 5 * time.Second,
	}
}

// Detect runs nvidia-smi and returns parsed GPUInfo entries.
// activeOwners maps GPU identifier (UUID or stringified index) -> active JobID.
// If nvidia-smi is not found on the system, Detect returns an empty slice and nil error.
func (d *Detector) Detect(ctx context.Context, activeOwners map[string]string) ([]model.GPUInfo, error) {
	bin := d.NvidiaSMI
	if bin == "" {
		bin = "nvidia-smi"
	}
	timeout := d.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(
		runCtx,
		bin,
		"--query-gpu=index,uuid,name,memory.total,memory.free,memory.used,utilization.gpu",
		"--format=csv,noheader,nounits",
	)
	configureProbe(cmd)
	cmd.WaitDelay = 500 * time.Millisecond
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if runCtx.Err() != nil {
			return nil, runCtx.Err()
		}
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
			return []model.GPUInfo{}, nil
		}
		var pathErr *os.PathError
		if errors.As(err, &pathErr) && errors.Is(pathErr.Err, os.ErrNotExist) {
			return []model.GPUInfo{}, nil
		}
		return nil, fmt.Errorf("nvidia-smi failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}

	return ParseCSV(stdout.String(), activeOwners, d.ExternalBusyThresholdMB)
}

// ParseCSV parses nvidia-smi CSV output (without header, nounits) and applies
// ownership and external-busy detection. A nonpositive limit selects the default percentage.
func ParseCSV(output string, activeOwners map[string]string, externalBusyThresholdMB int) ([]model.GPUInfo, error) {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return []model.GPUInfo{}, nil
	}

	r := csv.NewReader(strings.NewReader(trimmed))
	r.TrimLeadingSpace = true

	percent := 0
	if externalBusyThresholdMB <= 0 {
		percent = DefaultExternalBusyPercent
		externalBusyThresholdMB = DefaultExternalBusyThresholdMB
	}
	gpus := make([]model.GPUInfo, 0)
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parse nvidia-smi csv: %w", err)
		}
		if len(rec) < 7 {
			return nil, fmt.Errorf("parse nvidia-smi csv: expected 7 fields, got %d", len(rec))
		}

		idx, err := parseIntField(rec[0])
		if err != nil {
			return nil, fmt.Errorf("parse gpu index %q: %w", rec[0], err)
		}
		memTotal, err := parseIntField(rec[3])
		if err != nil {
			return nil, fmt.Errorf("parse memory.total %q: %w", rec[3], err)
		}
		memFree, err := parseIntField(rec[4])
		if err != nil {
			return nil, fmt.Errorf("parse memory.free %q: %w", rec[4], err)
		}
		memUsed, err := parseIntField(rec[5])
		if err != nil {
			return nil, fmt.Errorf("parse memory.used %q: %w", rec[5], err)
		}
		util, err := parseIntField(rec[6])
		if err != nil {
			return nil, fmt.Errorf("parse utilization.gpu %q: %w", rec[6], err)
		}

		uuid := strings.TrimSpace(rec[1])
		name := strings.TrimSpace(rec[2])

		owner := ""
		if activeOwners != nil {
			if jobID, ok := activeOwners[uuid]; ok {
				owner = jobID
			} else if jobID, ok := activeOwners[strconv.Itoa(idx)]; ok {
				owner = jobID
			}
		}

		g := model.GPUInfo{
			Index:         idx,
			UUID:          uuid,
			Name:          name,
			MemoryTotalMB: memTotal,
			MemoryFreeMB:  memFree,
			MemoryUsedMB:  memUsed,
			Utilization:   util,
			AssignedJobID: owner,
		}
		g.ExternalBusy = ExternallyBusy(g, percent, externalBusyThresholdMB)
		gpus = append(gpus, g)
	}
	return gpus, nil
}

func parseIntField(s string) (int, error) {
	v := strings.TrimSpace(s)
	if v == "" || strings.EqualFold(v, "N/A") || strings.EqualFold(v, "[N/A]") || strings.EqualFold(v, "[Not Supported]") {
		return 0, nil
	}
	return strconv.Atoi(v)
}
