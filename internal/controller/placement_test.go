package controller

import (
	"context"
	"encoding/json"
	"io"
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
	execErr error
}

func (c *placementClient) Status(context.Context, *model.Node) (*model.WorkerStatusResponse, error) {
	return c.status, nil
}

func (c *placementClient) Exec(_ context.Context, request model.WorkerExecRequest) (*model.WorkerExecResponse, error) {
	c.started = append(c.started, request)
	if c.execErr != nil {
		return nil, c.execErr
	}
	return &model.WorkerExecResponse{ExecutionID: request.ExecutionID}, nil
}

func (c *placementClient) MetricsFrom(context.Context, string, int64) ([]model.WorkerMetricEntry, int64, bool, error) {
	return nil, 0, true, nil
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
	node := &model.Node{ID: "test", DataDir: root, Kind: model.NodeKindLocal, DiskGuardMinFreeGB: 2}
	plan := &placement{node: node, gpus: []string{"selected"}}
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
	if len(client.started) != 1 || client.started[0].GPUs[0] != gpu.UUID || client.started[0].DiskGuard.MinFreeGB != 2 {
		t.Fatalf("unexpected dispatch: %+v", client.started)
	}
}

func TestAcceptedExecutionRetainsReservation(t *testing.T) {
	t.Run("running write failed", func(t *testing.T) { checkExecutionRecovery(t, nil) })
	t.Run("exec response lost", func(t *testing.T) { checkExecutionRecovery(t, io.ErrUnexpectedEOF) })
}

func checkExecutionRecovery(t *testing.T, execErr error) {
	t.Helper()
	root := t.TempDir()
	db, err := store.Open(filepath.Join(root, "controller.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	gpu := model.GPUInfo{UUID: "selected", MemoryTotalMB: 24000, MemoryFreeMB: 24000}
	node := &model.Node{ID: "local", Kind: model.NodeKindLocal, DataDir: root, Enabled: true, Status: model.NodeStatusOnline, GPUSnapshot: []model.GPUInfo{gpu}}
	if err := db.CreateNode(ctx, node); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateBatch(ctx, &model.Batch{ID: "batch"}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"one", "two"} {
		if err := db.CreateJob(ctx, &model.Job{ID: id, Name: id, BatchID: "batch", Command: []string{"true"}, GPUs: 1, WorkDir: t.TempDir()}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.DB().Exec("CREATE TRIGGER reject_running BEFORE UPDATE ON jobs WHEN NEW.status='running' BEGIN SELECT RAISE(ABORT, 'write failed'); END"); err != nil {
		t.Fatal(err)
	}
	c := New(Config{DataDir: root}, db, nil, nil, nil)
	client := &placementClient{execErr: execErr, status: &model.WorkerStatusResponse{GPUs: node.GPUSnapshot, GPUSampledAt: 100, WorkerTime: 101}}
	c.transport.RegisterDirect(node, client)
	c.nodeStatuses[node.ID] = client.status
	events, stop := c.events.Subscribe()
	defer stop()
	c.scheduleQueuedJobs(ctx)
	if len(client.started) != 1 {
		t.Fatalf("admissions on one GPU: %d", len(client.started))
	}
	req := client.started[0]
	exec := model.WorkerExecSummary{JobID: req.JobID, ExecutionID: req.ExecutionID, StartedAt: 100}
	c.reconcileRunningExec(ctx, client, exec, 0)
	for len(events) > 0 {
		ev := <-events
		var job model.Job
		if ev.Type == "job_updated" {
			if err := json.Unmarshal(ev.Data, &job); err != nil {
				t.Fatal(err)
			}
			if job.Status == model.JobStatusRunning {
				t.Fatal("published uncommitted running state")
			}
		}
	}
	got, err := db.GetJob(ctx, req.JobID)
	if err != nil || got.Status != model.JobStatusQueued || got.ExecutionID != req.ExecutionID || got.AwaitingDispatch() {
		t.Fatalf("lost reservation: %+v %v", got, err)
	}
	if _, err := db.DB().Exec("DROP TRIGGER reject_running"); err != nil {
		t.Fatal(err)
	}
	restarted := New(Config{DataDir: root}, db, nil, nil, nil)
	restarted.transport.RegisterDirect(node, client)
	restarted.nodeStatuses[node.ID] = client.status
	restarted.reconcileRunningExec(ctx, client, exec, 0)
	restarted.scheduleQueuedJobs(ctx)
	got, err = db.GetJob(ctx, req.JobID)
	if err != nil || got.Status != model.JobStatusRunning || got.StartedAt != 100 || got.ExecutionID != req.ExecutionID || len(client.started) != 1 {
		t.Fatalf("recovery: %+v %v admissions=%d", got, err, len(client.started))
	}
}
