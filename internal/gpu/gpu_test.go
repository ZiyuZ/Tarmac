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
	owners := map[string]string{
		"GPU-aaaa-1111": "job-123",
	}

	gpus, err := ParseCSV(sample, owners, 512)
	if err != nil {
		t.Fatalf("ParseCSV: %v", err)
	}
	if len(gpus) != 3 {
		t.Fatalf("expected 3 gpus, got %d", len(gpus))
	}

	// GPU 0: memory_used=564 > 512, but owned by Tarmac job-123 -> ExternalBusy=false.
	if gpus[0].ExternalBusy || gpus[0].AssignedJobID != "job-123" || gpus[0].MemoryTotalMB != 24564 {
		t.Fatalf("unexpected gpu[0]: %+v", gpus[0])
	}

	// GPU 1: memory_used=14564 > 512, unowned -> ExternalBusy=true.
	if !gpus[1].ExternalBusy || gpus[1].Utilization != 85 {
		t.Fatalf("unexpected gpu[1]: %+v", gpus[1])
	}

	// GPU 2: memory_used=164 <= 512, [N/A] utilization -> ExternalBusy=false, Utilization=0.
	if gpus[2].ExternalBusy || gpus[2].Utilization != 0 {
		t.Fatalf("unexpected gpu[2]: %+v", gpus[2])
	}
}

func TestDetectMissingBinary(t *testing.T) {
	d := NewDetector("/nonexistent/path/to/nvidia-smi-xyz", 512)
	gpus, err := d.Detect(context.Background(), nil)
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

	d := NewDetector(script, 512)
	gpus, err := d.Detect(context.Background(), nil)
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	if len(gpus) != 1 || gpus[0].UUID != "GPU-9999" || !gpus[0].ExternalBusy {
		t.Fatalf("unexpected gpus: %+v", gpus)
	}
}

func TestDefaultThresholdPerDevice(t *testing.T) {
	gpus, err := ParseCSV(`0, large, GPU, 24576, 18432, 6144, 1
1, small, GPU, 8192, 2048, 6144, 1
2, owned, GPU, 8192, 2048, 6144, 1
3, unknown, GPU, N/A, N/A, 6144, 1`, map[string]string{"owned": "job"}, 0)
	if err != nil || len(gpus) != 4 {
		t.Fatalf("parse: %v %+v", err, gpus)
	}
	for i, want := range []bool{false, true, false, true} {
		if gpus[i].ExternalBusy != want {
			t.Errorf("device %d: %+v", i, gpus[i])
		}
	}
}
