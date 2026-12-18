package cli

import (
	"strings"
	"testing"
)

func TestCheckCommandHostPaths(t *testing.T) {
	allowed := [][]string{
		{"uv", "run", "python", "train.py", "--out", "./results"},
		{"python3", "/tmp/script.py", "--config", "configs/base.yaml"},
		{"/usr/bin/env", "python3", "-m", "app", "--url", "https://example.com/home/foo"},
		{"bash", "-lc", `uv run python train.py --out "$TARMAC_OUTPUT_DIR"`},
	}
	for _, cmd := range allowed {
		if err := checkCommandHostPaths(cmd, false); err != nil {
			t.Errorf("unexpected error for %q: %v", cmd, err)
		}
	}

	blocked := [][]string{
		{"uv", "run", "python", "train.py", "--general.output_base_path", "/home/carla/dev/OmniAtten/.local/results"},
		{"uv", "run", "python", "train.py", "--train.finetune_from=/mnt/d/dev/OmniAtten/best_ckpt.pth"},
		{"python3", "train.py", "--out", "/Users/alice/results"},
		{"python3", "train.py", "--out", "~/results"},
		{"python3", "train.py", "--out", `C:\Users\alice\out`},
		{`uv run python train.py --out /home/carla/results`},
	}
	for _, cmd := range blocked {
		err := checkCommandHostPaths(cmd, false)
		if err == nil || !strings.Contains(err.Error(), "host-specific path") || strings.Contains(err.Error(), "--allow-host-paths") {
			t.Errorf("expected host path error without bypass hint for %q, got %v", cmd, err)
		}
		if err := checkCommandHostPaths(cmd, true); err != nil {
			t.Errorf("expected allowHostPaths=true to permit %q, got %v", cmd, err)
		}
	}
}
