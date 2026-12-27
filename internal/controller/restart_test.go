package controller

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/logpage"
	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
	"github.com/ZiyuZ/Tarmac/internal/transport"
)

type restartFakeWorker struct {
	transport.WorkerClient
	mu             sync.Mutex
	gpus           []model.GPUInfo
	running        []model.WorkerExecSummary
	completed      []model.WorkerExecSummary
	started        []model.WorkerExecRequest
	cancelled      []string
	acked          []string
	onSync         func()
	syncFilesCount int
}

func (w *restartFakeWorker) Status(context.Context, *model.Node) (*model.WorkerStatusResponse, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := model.NowUnix()
	return &model.WorkerStatusResponse{
		GPUs:         append([]model.GPUInfo(nil), w.gpus...),
		GPUSampledAt: now,
		WorkerTime:   now,
		Running:      append([]model.WorkerExecSummary(nil), w.running...),
		Completed:    append([]model.WorkerExecSummary(nil), w.completed...),
	}, nil
}

func (w *restartFakeWorker) Exec(_ context.Context, req model.WorkerExecRequest) (*model.WorkerExecResponse, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.started = append(w.started, req)
	w.running = append(w.running, model.WorkerExecSummary{
		ExecutionID: req.ExecutionID,
		JobID:       req.JobID,
		StartedAt:   model.NowUnix(),
	})
	return &model.WorkerExecResponse{ExecutionID: req.ExecutionID}, nil
}

func (w *restartFakeWorker) Cancel(_ context.Context, execID string, _ int) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.cancelled = append(w.cancelled, execID)
	return nil
}

func (w *restartFakeWorker) Ack(_ context.Context, execID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.acked = append(w.acked, execID)
	kept := w.completed[:0]
	for _, ex := range w.completed {
		if ex.ExecutionID != execID {
			kept = append(kept, ex)
		}
	}
	w.completed = kept
	return nil
}

func (w *restartFakeWorker) MetricsFrom(context.Context, string, int64) ([]model.WorkerMetricEntry, int64, bool, error) {
	return nil, 0, true, nil
}

func (w *restartFakeWorker) Logs(context.Context, string, logpage.Query, int64) (*model.WorkerLogsResponse, error) {
	return &model.WorkerLogsResponse{EOF: true}, nil
}

func (w *restartFakeWorker) FilesList(context.Context, string, string) (*model.WorkerFilesListResponse, error) {
	return &model.WorkerFilesListResponse{}, nil
}

func (w *restartFakeWorker) SyncPlan(_ context.Context, req model.SyncPlanRequest) (*model.SyncPlanResponse, error) {
	if w.onSync != nil {
		w.onSync()
	}
	var need []string
	for _, f := range req.Files {
		need = append(need, f.Path)
	}
	return &model.SyncPlanResponse{NeedUpload: need}, nil
}

func (w *restartFakeWorker) SyncApply(_ context.Context, _, _ string, tarGz io.Reader) error {
	_, _ = io.Copy(io.Discard, tarGz)
	w.mu.Lock()
	w.syncFilesCount++
	w.mu.Unlock()
	return nil
}

func (w *restartFakeWorker) completeCancelled(execID string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var found *model.WorkerExecSummary
	kept := w.running[:0]
	for _, ex := range w.running {
		if ex.ExecutionID == execID {
			cp := ex
			found = &cp
		} else {
			kept = append(kept, ex)
		}
	}
	w.running = kept
	if found != nil {
		found.Cancelled = true
		found.FinishedAt = model.NowUnix()
		w.completed = append(w.completed, *found)
	}
}

func TestRestartRunningJobBeatsHigherPriorityAndPreservesDependents(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	workDir := filepath.Join(dir, "proj")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "train.py"), []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := store.Open(filepath.Join(dir, "controller.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	c := New(Config{DataDir: dir}, st, nil, nil, nil)
	defer c.notify.Close()
	api := httptest.NewServer(c.Handler())
	defer api.Close()

	node := &model.Node{
		ID: "n1", Kind: model.NodeKindSSH, WorkRoot: "/workspaces", DataDir: "/data",
		Enabled: true, Status: model.NodeStatusOnline,
	}
	if err := st.CreateNode(ctx, node); err != nil {
		t.Fatal(err)
	}
	fw := &restartFakeWorker{
		gpus: []model.GPUInfo{{Index: 0, UUID: "gpu-0", MemoryTotalMB: 24000, MemoryFreeMB: 24000}},
	}
	c.transport.RegisterDirect(node, fw)

	_ = st.CreateBatch(ctx, &model.Batch{ID: "low", NotifyOn: model.NotifyEveryJob})
	_ = st.CreateBatch(ctx, &model.Batch{ID: "high", Priority: 100})
	jobA := &model.Job{ID: "job-a", BatchID: "low", Name: "train", Command: []string{"python", "train.py"}, WorkDir: workDir, GPUs: 1, Priority: -10}
	dep := &model.Job{ID: "job-dep", BatchID: "low", Name: "eval", Command: []string{"python", "eval.py"}, WorkDir: workDir, GPUs: 1, Priority: -10}
	_ = st.CreateJob(ctx, jobA)
	_ = st.CreateJob(ctx, dep)
	_ = st.AddJobDep(ctx, dep.ID, jobA.ID)

	c.Tick(ctx)
	gotA, _ := st.GetJob(ctx, jobA.ID)
	if gotA.Status != model.JobStatusRunning || gotA.Attempt != 1 {
		t.Fatalf("expected jobA running attempt 1, got %+v", gotA)
	}
	firstExec := gotA.ExecutionID

	jobB := &model.Job{ID: "job-b", BatchID: "high", Name: "urgent", Command: []string{"python", "other.py"}, GPUs: 1, Priority: 100}
	_ = st.CreateJob(ctx, jobB)
	_ = os.WriteFile(filepath.Join(workDir, "train.py"), []byte("v2\n"), 0o644)

	code, body := doJSONReq(t, http.MethodPost, api.URL+"/api/jobs/"+jobA.ID+"/restart", nil)
	if code != http.StatusAccepted {
		t.Fatalf("expected 202 from restart, got %d: %s", code, body)
	}
	code, body = doJSONReq(t, http.MethodGet, api.URL+"/api/jobs/"+jobA.ID, nil)
	var view model.Job
	if code != http.StatusOK || json.Unmarshal(body, &view) != nil || !view.Restarting {
		t.Fatalf("expected restarting=true, got %+v", view)
	}

	fw.completeCancelled(firstExec)
	c.Tick(ctx)

	gotA, _ = st.GetJob(ctx, jobA.ID)
	if gotA.Status != model.JobStatusRunning || gotA.Attempt != 2 || gotA.ExecutionID == firstExec || gotA.Priority != -10 {
		t.Fatalf("expected jobA running attempt 2, got %+v", gotA)
	}
	gotB, _ := st.GetJob(ctx, jobB.ID)
	if gotB.Status != model.JobStatusQueued {
		t.Fatalf("higher priority jobB should not have stolen slot from restarting jobA: %+v", gotB)
	}
	gotDep, _ := st.GetJob(ctx, dep.ID)
	if gotDep.Status != model.JobStatusQueued {
		t.Fatalf("downstream dependent should stay queued across restart: %+v", gotDep)
	}
}

func TestRestartWhileSyncingAbortsStaleLaunch(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	workDir := filepath.Join(dir, "proj")
	_ = os.MkdirAll(workDir, 0o755)
	_ = os.WriteFile(filepath.Join(workDir, "train.py"), []byte("v1\n"), 0o644)

	st, err := store.Open(filepath.Join(dir, "controller.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	c := New(Config{DataDir: dir}, st, nil, nil, nil)
	defer c.notify.Close()
	api := httptest.NewServer(c.Handler())
	defer api.Close()

	node := &model.Node{ID: "n1", Kind: model.NodeKindSSH, WorkRoot: "/workspaces", DataDir: "/data", Enabled: true, Status: model.NodeStatusOnline}
	_ = st.CreateNode(ctx, node)
	triggered := false
	fw := &restartFakeWorker{}
	fw.onSync = func() {
		if triggered {
			return
		}
		triggered = true
		code, body := doJSONReq(t, http.MethodPost, api.URL+"/api/jobs/j-sync/restart", nil)
		if code != http.StatusAccepted {
			t.Errorf("restart during sync failed: %d %s", code, body)
		}
	}
	c.transport.RegisterDirect(node, fw)

	_ = st.CreateBatch(ctx, &model.Batch{ID: "b1"})
	job := &model.Job{ID: "j-sync", BatchID: "b1", Name: "sync", Command: []string{"python", "train.py"}, WorkDir: workDir}
	_ = st.CreateJob(ctx, job)

	c.Tick(ctx)
	if len(fw.started) != 0 {
		t.Fatalf("expected stale launch aborted, got %d starts", len(fw.started))
	}
	c.Tick(ctx)
	got, _ := st.GetJob(ctx, job.ID)
	if got.Status != model.JobStatusRunning || got.Attempt != 1 || len(fw.started) != 1 {
		t.Fatalf("expected job running attempt 1 after re-sync, got %+v starts=%d", got, len(fw.started))
	}
}
