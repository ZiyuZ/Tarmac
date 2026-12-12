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

// DefaultExternalBusyPercent applies independently to each device.
const DefaultExternalBusyPercent = 50

// ApplyVRAMLimit evaluates a device under the current controller policy.
// Missing capacity blocks percentage-based scheduling on this GPU only.
func ApplyVRAMLimit(g *model.GPUInfo, percent int) {
	check := g.AssignedJobID == "" && percent > 0
	g.VRAMCapacityPending = check && g.MemoryTotalMB <= 0
	g.ExternalBusy = check && g.MemoryTotalMB > 0 && int64(g.MemoryUsedMB)*100 > int64(g.MemoryTotalMB)*int64(percent)
}

// Detector queries GPU state via nvidia-smi without CGO.
type Detector struct {
	NvidiaSMI string
	Timeout   time.Duration
}

func NewDetector(nvidiaSMI string) *Detector {
	if nvidiaSMI == "" {
		nvidiaSMI = "nvidia-smi"
	}
	return &Detector{NvidiaSMI: nvidiaSMI, Timeout: 5 * time.Second}
}

// Detect returns raw telemetry. Ownership and scheduling can change between probes.
// If nvidia-smi is not found on the system, Detect returns an empty slice and nil error.
func (d *Detector) Detect(ctx context.Context) ([]model.GPUInfo, error) {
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

	return ParseCSV(stdout.String())
}

// ParseCSV parses nvidia-smi CSV output (without header, nounits).
func ParseCSV(output string) ([]model.GPUInfo, error) {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return []model.GPUInfo{}, nil
	}

	r := csv.NewReader(strings.NewReader(trimmed))
	r.TrimLeadingSpace = true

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

		gpus = append(gpus, model.GPUInfo{
			Index:         idx,
			UUID:          strings.TrimSpace(rec[1]),
			Name:          strings.TrimSpace(rec[2]),
			MemoryTotalMB: memTotal,
			MemoryFreeMB:  memFree,
			MemoryUsedMB:  memUsed,
			Utilization:   util,
		})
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
