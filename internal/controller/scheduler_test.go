package controller

import (
	"encoding/json"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestQueueReasons(t *testing.T) {
	env := setupTestController(t)
	registerAndStartLocalNode(t, env)
	n := &model.Node{ID: "local", Enabled: true, Status: model.NodeStatusOnline, GPUSnapshot: []model.GPUInfo{{UUID: "gpu", MemoryTotalMB: 1000, MemoryUsedMB: 600, MemoryFreeMB: 400}}}
	scheduler := &Controller{transport: env.ctrl.transport, settings: defaultSettings(), nodeStatuses: map[string]*model.WorkerStatusResponse{"local": {GPUSampledAt: 100, WorkerTime: 101}}}
	check := func(j model.Job, code string) {
		t.Helper()
		_, r := scheduler.matchNode(&j, []*model.Node{n}, map[workspace]bool{{"local", "dir"}: true}, nil)
		if len(r) != 1 || r[0].Code != code {
			t.Fatalf("wanted %s, got %+v", code, r)
		}
	}
	check(model.Job{GPUs: 1}, "external")
	check(model.Job{GPUs: 2}, "gpu_count")
	check(model.Job{WorkDir: "dir"}, "workspace")
	check(model.Job{NodeReq: "missing"}, "no_node")
	check(model.Job{RequireTags: []string{"missing"}}, "tags")
	n.GPUSnapshot[0].MemoryUsedMB = 200
	check(model.Job{GPUs: 1, MinVRAMMB: 900}, "vram")
	n.GPUSnapshot[0].AssignedJobID = "other"
	check(model.Job{GPUs: 1}, "gpu_busy")
	scheduler.nodeStatuses["local"].DiskSpaces = []model.DiskSpace{{Path: "/mnt/e"}}
	n.ExtraDiskPaths = []string{"/mnt/e"}
	check(model.Job{}, "disk")
	scheduler.nodeStatuses["local"].DiskSpaces[0].FreeGB = 3
	check(model.Job{}, "disk")
	n.DiskGuardMinFreeGB = 2
	check(model.Job{GPUs: 1}, "gpu_busy")
	n.DiskGuardMinFreeGB = 0
	check(model.Job{}, "disk")
	scheduler.nodeStatuses["local"].DiskSpaces[0].Unavailable = true
	check(model.Job{GPUs: 1}, "gpu_busy")
	n.Paused = true
	check(model.Job{}, "paused")
	n.Paused = false
	n.Enabled = false
	check(model.Job{}, "disabled")
	dep := &model.Job{DependsOn: []string{"upstream"}}
	if wait, blocked := pendingDependency(dep, map[string]*model.Job{"upstream": {Status: model.JobStatusRunning}}); wait != "upstream" || blocked {
		t.Fatal("missing dependency reason")
	}
}

func TestQueueVRAMCapacityAndAvailability(t *testing.T) {
	small := model.GPUInfo{UUID: "small", MemoryTotalMB: 4096, MemoryFreeMB: 4096}
	large := model.GPUInfo{UUID: "large", MemoryTotalMB: 8192, MemoryFreeMB: 8192}
	busy := large
	busy.AssignedJobID = "running"
	lowFree := large
	lowFree.MemoryFreeMB--
	unknown := model.GPUInfo{UUID: "unknown"}
	for _, tc := range []struct {
		name    string
		gpus    int
		devices []model.GPUInfo
		want    string
	}{
		{"one undersized GPU", 1, []model.GPUInfo{small}, "vram_limit"},
		{"per-card requirement", 2, []model.GPUInfo{large, small}, "vram_limit"},
		{"one unknown cannot satisfy two", 2, []model.GPUInfo{small, unknown}, "vram_limit"},
		{"missing sample may qualify", 1, []model.GPUInfo{small, unknown}, "vram_capacity"},
		{"missing sample needed", 2, []model.GPUInfo{unknown, lowFree}, "vram_capacity"},
		{"missing sample optional", 1, []model.GPUInfo{lowFree, unknown}, "vram"},
		{"busy card alone sufficient", 1, []model.GPUInfo{busy, unknown}, "gpu_busy"},
		{"busy GPU may qualify", 1, []model.GPUInfo{busy, small}, "gpu_busy"},
		{"low free memory is temporary", 1, []model.GPUInfo{lowFree, small}, "vram"},
		{"exact fit", 1, []model.GPUInfo{small, large}, ""},
		{"too few GPUs", 2, []model.GPUInfo{small}, "gpu_count"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			job := &model.Job{GPUs: tc.gpus, MinVRAMMB: 8192}
			ids, why := selectGPUs(job, tc.devices, nil, defaultSettings())
			if why.Code != tc.want || (tc.want == "") != (len(ids) == tc.gpus) {
				t.Fatalf("wanted %q, got %+v, ids %v", tc.want, why, ids)
			}
		})
	}
}

func TestUnhealthyGPUSampleDoesNotBlockCPUJobs(t *testing.T) {
	env := setupTestController(t)
	registerAndStartLocalNode(t, env)
	c := env.ctrl
	node := &model.Node{ID: "local", Enabled: true, Status: model.NodeStatusOnline, GPUSnapshot: []model.GPUInfo{{UUID: "GPU-test", MemoryTotalMB: 1000, MemoryFreeMB: 1000}}}
	// Isolate scheduler state from the test controller's live reconciliation loop.
	scheduler := &Controller{transport: c.transport, settings: defaultSettings(), nodeStatuses: map[string]*model.WorkerStatusResponse{"local": {GPUProbeError: "deadline exceeded"}}}
	nodes := []*model.Node{node}
	if chosen, why := scheduler.matchNode(&model.Job{GPUs: 1}, nodes, nil, nil); chosen != nil || len(why) != 1 || why[0].Code != "gpu_probe" {
		t.Fatalf("dispatched on stale data: %+v", why)
	}
	if chosen, _ := scheduler.matchNode(&model.Job{}, nodes, nil, nil); chosen == nil {
		t.Fatal("blocked CPU job")
	}
	scheduler.nodeStatuses["local"] = &model.WorkerStatusResponse{GPUSampledAt: 100, WorkerTime: 115}
	if chosen, why := scheduler.matchNode(&model.Job{GPUs: 1}, nodes, nil, nil); chosen != nil || len(why) != 1 || why[0].Code != "gpu_probe" {
		t.Fatal("dispatched on expired sample")
	}
	scheduler.nodeStatuses["local"].GPUSampledAt = 115
	if chosen, _ := scheduler.matchNode(&model.Job{GPUs: 1}, nodes, nil, nil); chosen == nil {
		t.Fatal("GPU did not recover")
	}
}

func TestCancelledQueueSnapshotCannotDispatch(t *testing.T) {
	env := setupTestController(t)
	registerAndStartLocalNode(t, env)
	// Keep the background scheduler from claiming the job during this test.
	code, data := doJSONReq(t, "POST", env.baseURL+"/api/jobs", map[string]any{
		"batch_id": "cancel", "name": "queued", "command": []string{"true"},
		"require_tags": []string{"unavailable"},
	})
	var candidate model.Job
	if code != 201 || json.Unmarshal(data, &candidate) != nil || candidate.Status != model.JobStatusQueued {
		t.Fatalf("submit: %d %s", code, data)
	}
	code, data = doJSONReq(t, "POST", env.baseURL+"/api/jobs/"+candidate.ID+"/cancel", nil)
	if code != 200 {
		t.Fatalf("cancel: %d %s", code, data)
	}
	node, err := env.store.GetNode(t.Context(), "local")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.ctrl.claimJob(t.Context(), &candidate, &placement{node: node}); err == nil {
		t.Fatal("claimed a cancelled job using a stale queue snapshot")
	}
	stored, err := env.store.GetJob(t.Context(), candidate.ID)
	if err != nil || stored.Status != model.JobStatusCancelled || stored.Attempt != 0 {
		t.Fatalf("cancel overwritten: %+v, %v", stored, err)
	}
}
