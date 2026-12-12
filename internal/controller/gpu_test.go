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
	// Recompute the flag using the current policy, even on an older sample.
	node := &model.Node{ID: "local", Enabled: true, Status: model.NodeStatusOnline,
		GPUSnapshot: []model.GPUInfo{{Index: 2, MemoryTotalMB: 8192, MemoryUsedMB: 768, MemoryFreeMB: 4096, ExternalBusy: true}}}
	match := func(minFree int, reserved map[string]map[string]bool) bool {
		nodeMatch, _ := env.ctrl.matchNode(&model.Job{GPUs: 1, MinVRAMMB: minFree}, []*model.Node{node}, nil, reserved)
		return nodeMatch != nil
	}
	if !match(4096, nil) {
		t.Fatal("stale busy flag overrode 50% default")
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
		{1, false, false, true}, {10, true, false, true}, {90, true, false, false}, {0, true, false, false},
	} {
		code, data := doJSONReq(t, "PUT", env.baseURL+"/api/settings", map[string]int{"external_gpu_busy_percent": tc.limit})
		if code != 200 || loadSettings(env.store).ExternalGPUBusyPercent != tc.limit {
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

func TestUnknownVRAMCapacity(t *testing.T) {
	job := &model.Job{GPUs: 1}
	settings := defaultSettings()
	node := &model.Node{GPUSnapshot: []model.GPUInfo{{UUID: "unknown", Index: 2, ExternalBusy: true}}}
	for _, used := range []int{0, 2048} {
		node.GPUSnapshot[0].MemoryUsedMB = used
		applyGPUThreshold(node, settings)
		if card := node.GPUSnapshot[0]; card.ExternalBusy || !card.VRAMCapacityPending {
			t.Fatalf("missing capacity was misclassified: %+v", card)
		}
		if ids, reason := selectGPUs(job, node.GPUSnapshot, nil, settings); len(ids) != 0 || reason.Code != "vram_capacity" || reason.Detail != "GPU 2" {
			t.Fatalf("expected capacity wait: %v %+v", ids, reason)
		}
	}
	if _, reason := selectGPUs(&model.Job{}, node.GPUSnapshot, nil, settings); reason.Code != "" {
		t.Fatalf("blocked CPU job: %+v", reason)
	}
	node.GPUSnapshot = append(node.GPUSnapshot, model.GPUInfo{UUID: "known", MemoryTotalMB: 8192})
	if ids, _ := selectGPUs(job, node.GPUSnapshot, nil, settings); len(ids) != 1 || ids[0] != "known" {
		t.Fatalf("did not use healthy GPU: %v", ids)
	}
	node.GPUSnapshot = node.GPUSnapshot[:1]
	disabled := model.Settings{ExternalGPUBusyPercent: 0}
	applyGPUThreshold(node, disabled)
	if card := node.GPUSnapshot[0]; card.ExternalBusy || card.VRAMCapacityPending {
		t.Fatalf("disabled filter: %+v", card)
	}
	if ids, _ := selectGPUs(job, node.GPUSnapshot, nil, disabled); len(ids) != 1 {
		t.Fatal("disabled filter blocked job")
	}
	if _, reason := selectGPUs(&model.Job{GPUs: 1, MinVRAMMB: 1024}, node.GPUSnapshot, nil, disabled); reason.Code != "vram" {
		t.Fatalf("disabled filter ignored job VRAM requirement: %+v", reason)
	}
	node.GPUSnapshot[0].MemoryTotalMB = 4096
	if ids, _ := selectGPUs(job, node.GPUSnapshot, nil, settings); len(ids) != 1 {
		t.Fatal("still blocked after recovering capacity")
	}
}
