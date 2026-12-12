package controller

import (
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestQueueReasons(t *testing.T) {
	env := setupTestController(t)
	registerAndStartLocalNode(t, env)
	n := &model.Node{ID: "local", Enabled: true, Status: model.NodeStatusOnline, GPUSnapshot: []model.GPUInfo{{UUID: "gpu", MemoryTotalMB: 1000, MemoryUsedMB: 600, MemoryFreeMB: 400}}}
	check := func(j model.Job, code string) {
		t.Helper()
		_, _, r := env.ctrl.matchNode(&j, []*model.Node{n}, map[string]bool{"local|dir": true}, nil)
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

func TestUnhealthyGPUSampleDoesNotBlockCPUJobs(t *testing.T) {
	env := setupTestController(t)
	registerAndStartLocalNode(t, env)
	c := env.ctrl
	node := &model.Node{ID: "local", Enabled: true, Status: model.NodeStatusOnline, GPUSnapshot: []model.GPUInfo{{UUID: "GPU-test", MemoryTotalMB: 1000, MemoryFreeMB: 1000}}}
	// Isolate scheduler state from the test controller's live reconciliation loop.
	scheduler := &Controller{transport: c.transport, settings: defaultSettings(), nodeStatuses: map[string]*model.WorkerStatusResponse{"local": {GPUProbeError: "deadline exceeded"}}}
	nodes := []*model.Node{node}
	if chosen, _, why := scheduler.matchNode(&model.Job{GPUs: 1}, nodes, nil, nil); chosen != nil || len(why) != 1 || why[0].Code != "gpu_probe" {
		t.Fatalf("dispatched on stale data: %+v", why)
	}
	if chosen, _, _ := scheduler.matchNode(&model.Job{}, nodes, nil, nil); chosen == nil {
		t.Fatal("blocked CPU job")
	}
	scheduler.nodeStatuses["local"].GPUProbeError = ""
	if chosen, _, _ := scheduler.matchNode(&model.Job{GPUs: 1}, nodes, nil, nil); chosen == nil {
		t.Fatal("GPU did not recover")
	}
}
