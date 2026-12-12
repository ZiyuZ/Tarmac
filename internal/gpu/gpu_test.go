package gpu

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestParseCSV(t *testing.T) {
	sample := `0, GPU-aaaa-1111, NVIDIA GeForce RTX 4090, 24564, 24000, 564, 0
1, GPU-bbbb-2222, NVIDIA GeForce RTX 4090, 24564, 10000, 14564, 85
2, GPU-cccc-3333, NVIDIA GeForce RTX 4090, 24564, 24400, 164, [N/A]
`
	gpus, err := ParseCSV(sample)
	if err != nil {
		t.Fatalf("ParseCSV: %v", err)
	}
	if len(gpus) != 3 || gpus[0].MemoryTotalMB != 24564 || gpus[1].MemoryUsedMB != 14564 ||
		gpus[1].Utilization != 85 || gpus[2].Utilization != 0 {
		t.Fatalf("unexpected GPU telemetry: %+v", gpus)
	}
}

func TestDetectMissingBinary(t *testing.T) {
	d := NewDetector("/nonexistent/path/to/nvidia-smi-xyz")
	gpus, err := d.Detect(context.Background())
	if err != nil {
		t.Fatalf("expected nil error for missing nvidia-smi, got %v", err)
	}
	if len(gpus) != 0 {
		t.Fatalf("expected 0 gpus, got %d", len(gpus))
	}
}

func TestDetectCustomScript(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "fake-nvidia-smi")
	content := `#!/bin/sh
echo "0, GPU-9999, NVIDIA A100-SXM4-80GB, 81920, 80000, 1920, 12"
`
	if err := os.WriteFile(script, []byte(content), 0o755); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	d := NewDetector(script)
	gpus, err := d.Detect(context.Background())
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	if len(gpus) != 1 || gpus[0].UUID != "GPU-9999" || gpus[0].MemoryUsedMB != 1920 {
		t.Fatalf("unexpected gpus: %+v", gpus)
	}
}

func TestDefaultThresholdPerDevice(t *testing.T) {
	gpus, err := ParseCSV(`0, large, GPU, 24576, 18432, 6144, 1
1, small, GPU, 8192, 2048, 6144, 1
2, owned, GPU, 8192, 2048, 6144, 1
3, unknown, GPU, N/A, N/A, 6144, 1`)
	if err != nil || len(gpus) != 4 {
		t.Fatalf("parse: %v %+v", err, gpus)
	}
	gpus[2].AssignedJobID = "job"
	for i, want := range []bool{false, true, false, false} {
		ApplyVRAMLimit(&gpus[i], DefaultExternalBusyPercent)
		if gpus[i].ExternalBusy != want || gpus[i].VRAMCapacityPending != (i == 3) {
			t.Errorf("device %d: %+v", i, gpus[i])
		}
	}
}
