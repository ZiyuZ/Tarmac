package controller

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
	"github.com/ZiyuZ/Tarmac/internal/transport"
)

type placementClient struct {
	transport.WorkerClient
	status  *model.WorkerStatusResponse
	started []model.WorkerExecRequest
}

func (c *placementClient) Status(context.Context) (*model.WorkerStatusResponse, error) {
	return c.status, nil
}

func (c *placementClient) Exec(_ context.Context, request model.WorkerExecRequest) (*model.WorkerExecResponse, error) {
	c.started = append(c.started, request)
	return &model.WorkerExecResponse{ExecutionID: request.ExecutionID, Status: "running"}, nil
}

func TestResolvedWorkspaceCollision(t *testing.T) {
	root := t.TempDir()
	sourceA, sourceB := filepath.Join(root, "first", "train"), filepath.Join(root, "second", "train")
	for _, src := range []string{sourceA, sourceB} {
		if err := os.MkdirAll(src, 0755); err != nil {
			t.Fatal(err)
		}
	}
	node := &model.Node{ID: "remote", Kind: model.NodeKindSSH, WorkRoot: "/workspaces", Enabled: true, Status: model.NodeStatusOnline}
	manager := transport.NewManager(transport.ManagerConfig{})
	manager.RegisterDirect(node, &placementClient{})
	c := &Controller{transport: manager}
	nodes := []*model.Node{node}
	first, _ := c.matchNode(&model.Job{WorkDir: sourceA}, nodes, nil, nil)
	if first == nil || first.targetDir != "/workspaces/train" {
		t.Fatalf("unexpected placement: %+v", first)
	}
	active := map[workspace]bool{{node.ID, first.targetDir}: true}
	job := &model.Job{WorkDir: sourceB, CleanWorkspace: true}
	if next, why := c.matchNode(job, nodes, active, nil); next != nil || len(why) != 1 || why[0].Code != "workspace" {
		t.Fatalf("conflicting workspace: %+v %+v", next, why)
	}
	if err := os.WriteFile(filepath.Join(sourceB, ".tarmac.toml"), []byte("project = \"another-training-run\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if next, _ := c.matchNode(job, nodes, active, nil); next == nil || next.targetDir != "/workspaces/another-training-run" {
		t.Fatalf("separate project should be available: %+v", next)
	}
}

func TestDispatchRechecksReservedGPUBeforeExecution(t *testing.T) {
	root := t.TempDir()
	db, err := store.Open(filepath.Join(root, "controller.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	if err := db.CreateBatch(ctx, &model.Batch{ID: "train"}); err != nil {
		t.Fatal(err)
	}
	job := &model.Job{ID: "job", BatchID: "train", Name: "fit", Command: []string{"true"}, GPUs: 1, MinVRAMMB: 4000}
	if err := db.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	c := New(Config{DataDir: root}, db, nil, nil, nil)
	node := &model.Node{ID: "test", DataDir: root, Kind: model.NodeKindLocal}
	plan := &placement{node: node, storageID: "original", gpus: []string{"selected"}}
	gpu := model.GPUInfo{UUID: "selected", MemoryTotalMB: 24000, MemoryFreeMB: 24000}
	other := gpu
	other.UUID = "other"
	busy := gpu
	busy.MemoryUsedMB = 13000
	low := gpu
	low.MemoryFreeMB = 3900
	client := &placementClient{}
	c.transport.RegisterDirect(node, client)
	for _, status := range []*model.WorkerStatusResponse{
		{GPUs: []model.GPUInfo{gpu}, GPUProbeError: "probe stalled", GPUSampledAt: 100, WorkerTime: 101},
		{GPUs: []model.GPUInfo{gpu}, GPUSampledAt: 70, WorkerTime: 101},
		{GPUs: []model.GPUInfo{other}, GPUSampledAt: 100, WorkerTime: 101},
		{GPUs: []model.GPUInfo{busy, other}, GPUSampledAt: 100, WorkerTime: 101},
		{GPUs: []model.GPUInfo{low}, GPUSampledAt: 100, WorkerTime: 101},
	} {
		client.status = status
		if err := c.dispatchJob(ctx, job, plan); err == nil {
			t.Fatal("started with stale or unusable device")
		}
		saved, err := db.GetJob(ctx, job.ID)
		if err != nil || saved.Attempt != 0 || saved.ExecutionID != "" || saved.Status != model.JobStatusQueued || len(client.started) > 0 {
			t.Fatalf("unexpected retry or launch: %+v (%v)", saved, err)
		}
	}
	client.status = &model.WorkerStatusResponse{GPUs: []model.GPUInfo{other, gpu}, GPUSampledAt: 100, WorkerTime: 101}
	if err := c.dispatchJob(ctx, job, plan); err != nil {
		t.Fatal(err)
	}
	if len(client.started) != 1 || client.started[0].StorageID != plan.storageID || client.started[0].GPUs[0] != gpu.UUID {
		t.Fatalf("unexpected dispatch: %+v", client.started)
	}
}
