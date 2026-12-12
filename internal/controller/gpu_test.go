package controller

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestGPUThresholdLiveUpdate(t *testing.T) {
	env := setupTestController(t)
	registerAndStartLocalNode(t, env)
	deadline := time.Now().Add(3 * time.Second)
	for {
		code, data := doJSONReq(t, "GET", env.baseURL+"/api/nodes", nil)
		var nodes []model.Node
		if code == 200 && json.Unmarshal(data, &nodes) == nil && len(nodes) == 1 && len(nodes[0].GPUSnapshot) == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("waiting for initial GPU sample: %d %s", code, data)
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Reuse a snapshot from a legacy worker, even after settings change.
	node := &model.Node{ID: "local", Enabled: true, Status: model.NodeStatusOnline,
		GPUSnapshot: []model.GPUInfo{{Index: 2, MemoryTotalMB: 8192, MemoryUsedMB: 768, MemoryFreeMB: 4096, ExternalBusy: true}}}
	match := func(minFree int, reserved map[string]map[string]bool) bool {
		nodeMatch, _, _ := env.ctrl.matchNode(&model.Job{GPUs: 1, MinVRAMMB: minFree}, []*model.Node{node}, nil, reserved)
		return nodeMatch != nil
	}
	if !match(4096, nil) {
		t.Fatal("legacy busy flag overrode 50% default")
	}
	node.GPUSnapshot[0].MemoryUsedMB = 4096
	if !match(0, nil) {
		t.Fatal("exactly half should be allowed")
	}
	node.GPUSnapshot[0].MemoryUsedMB++
	if match(0, nil) {
		t.Fatal("above half should be skipped")
	}
	code, data := doJSONReq(t, "PUT", env.baseURL+"/api/settings", map[string]int{"external_gpu_busy_percent": 70})
	if code != 200 || !match(0, nil) || loadSettings(env.store).ExternalGPUBusyPercent != 70 {
		t.Fatalf("70%% update: %d %s", code, data)
	}
	node.GPUSnapshot[0].MemoryUsedMB = 768
	for _, tc := range []struct {
		limit                           int
		eligible, firstBusy, secondBusy bool
	}{
		{163, false, true, true}, {164, false, false, true}, {767, false, false, true}, {768, true, false, true}, {0, true, false, false},
	} {
		code, data := doJSONReq(t, "PUT", env.baseURL+"/api/settings", map[string]int{"external_gpu_busy_mb": tc.limit})
		if code != 200 || loadSettings(env.store).ExternalGPUBusyMB != tc.limit {
			t.Fatalf("save %d: %d %s", tc.limit, code, data)
		}
		if match(4096, nil) != tc.eligible {
			t.Fatalf("unexpected match at %d", tc.limit)
		}
		code, data = doJSONReq(t, "GET", env.baseURL+"/api/nodes", nil)
		var nodes []model.Node
		if code != 200 || json.Unmarshal(data, &nodes) != nil || len(nodes) != 1 || len(nodes[0].GPUSnapshot) != 2 {
			t.Fatalf("nodes: %d %s", code, data)
		}
		gpus := nodes[0].GPUSnapshot
		if gpus[0].ExternalBusy != tc.firstBusy || gpus[1].ExternalBusy != tc.secondBusy {
			t.Fatalf("limit %d: %+v", tc.limit, gpus)
		}
	}
	if match(4097, nil) || match(0, map[string]map[string]bool{"local": {"2": true}}) {
		t.Fatal("minimum memory or index reservation ignored")
	}
	node.GPUSnapshot[0].AssignedJobID = "other"
	if match(0, nil) {
		t.Fatal("assigned GPU reused")
	}
}

func TestLegacyGPUThreshold(t *testing.T) {
	env := setupTestController(t)
	if err := env.store.SetSettings(t.Context(), map[string]string{"external_gpu_busy_mb": "2048"}); err != nil {
		t.Fatal(err)
	}
	got := loadSettings(env.store)
	if got.ExternalGPUBusyPercent != 0 || got.ExternalGPUBusyMB != 2048 {
		t.Fatalf("legacy limit changed: %+v", got)
	}
}

func TestLegacyDefaultThreshold(t *testing.T) {
	env := setupTestController(t)
	if err := env.store.SetSettings(t.Context(), map[string]string{"external_gpu_busy_mb": "1024"}); err != nil {
		t.Fatal(err)
	}
	if got := loadSettings(env.store); got.ExternalGPUBusyPercent != 50 {
		t.Fatalf("expected percent default: %+v", got)
	}
	if err := env.store.SetSettings(t.Context(), map[string]string{"external_gpu_busy_percent": "0"}); err != nil {
		t.Fatal(err)
	}
	if got := loadSettings(env.store); got.ExternalGPUBusyPercent != 0 || got.ExternalGPUBusyMB != 1024 {
		t.Fatalf("explicit fixed mode lost: %+v", got)
	}
}
