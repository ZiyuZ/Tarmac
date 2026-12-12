//go:build unix

package gpu

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCancelProbeWithDescendants(t *testing.T) {
	script := filepath.Join(t.TempDir(), "smi")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nsleep 5 &\nwait\n"), 0700); err != nil {
		t.Fatal(err)
	}
	d := NewDetector(script, 0)
	d.Timeout = 80 * time.Millisecond
	start := time.Now()
	_, err := d.Detect(context.Background(), nil)
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 2*time.Second {
		t.Fatalf("timeout took %v: %v", time.Since(start), err)
	}
}
