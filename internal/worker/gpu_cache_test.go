package worker

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestStatusDuringUninterruptibleGPUProbe(t *testing.T) {
	s, err := NewServer(Config{Token: "test", DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(s.Handler())
	defer httpServer.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	release := make(chan struct{})
	defer close(release)
	var calls atomic.Int32
	blocked := make(chan struct{})
	go s.gpuCache.run(ctx, 5*time.Millisecond, 50*time.Millisecond, func(context.Context) ([]model.GPUInfo, error) {
		n := calls.Add(1)
		if n == 2 {
			close(blocked)
			<-release
		} // Simulate a kernel wait that ignores cancellation.
		return []model.GPUInfo{{UUID: "card", MemoryTotalMB: 100, MemoryUsedMB: 90, Utilization: int(n)}}, nil
	})
	select {
	case <-blocked:
	case <-time.After(time.Second):
		t.Fatal("probe never started")
	}
	time.Sleep(75 * time.Millisecond)
	client := http.Client{Timeout: time.Second}
	status := func() model.WorkerStatusResponse {
		req, _ := http.NewRequest("GET", httpServer.URL+"/status", nil)
		req.Header.Set("Authorization", "Bearer test")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var result model.WorkerStatusResponse
		if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&result) != nil || len(result.GPUs) != 1 {
			t.Fatalf("invalid status %+v", result)
		}
		return result
	}
	for range 5 {
		got := status()
		if got.GPUProbeError == "" || got.GPUSampledAt == 0 || got.GPUs[0].Utilization != 1 || got.GPUs[0].MemoryUsedMB != 90 || got.GPUs[0].ExternalBusy || calls.Load() != 2 {
			t.Fatalf("stale snapshot %+v calls=%d", got, calls.Load())
		}
	}
	owned, _, _ := s.gpuCache.snapshot(map[string]string{"card": "active"})
	if owned[0].AssignedJobID != "active" || owned[0].ExternalBusy || status().GPUs[0].AssignedJobID != "" {
		t.Fatal("stale ownership or mutated cached snapshot")
	}
	release <- struct{}{}
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if got := status(); got.GPUProbeError == "" && got.GPUs[0].Utilization >= 3 {
			return
		}
	}
	t.Fatal("probe did not recover")
}

func TestGPUSnapshotUnknownCapacity(t *testing.T) {
	cache := gpuCache{sampledAt: 1, devices: []model.GPUInfo{{UUID: "card", Index: 3, MemoryUsedMB: 2048}}}
	sample, _, problem := cache.snapshot(nil)
	if problem != "" || sample[0].MemoryTotalMB != 0 || sample[0].VRAMCapacityPending || sample[0].ExternalBusy {
		t.Fatalf("unknown capacity: %+v (%s)", sample, problem)
	}
	assigned, _, _ := cache.snapshot(map[string]string{"3": "job"})
	if assigned[0].AssignedJobID != "job" || assigned[0].VRAMCapacityPending || assigned[0].ExternalBusy {
		t.Fatalf("assigned card: %+v", assigned)
	}
}
