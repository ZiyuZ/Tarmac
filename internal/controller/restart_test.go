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
	storageID      string
	gpus           []model.GPUInfo
	running        []model.WorkerExecSummary
	completed      []model.WorkerExecSummary
	started        []model.WorkerExecRequest
	cancelled      []string
	acked          []string
	onSync         func()
	syncFilesCount int
}

func (w *restartFakeWorker) Status(context.Context) (*model.WorkerStatusResponse, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := model.NowUnix()
	return &model.WorkerStatusResponse{
		StorageID:    w.storageID,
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
	return &model.WorkerExecResponse{ExecutionID: req.ExecutionID, Status: "running"}, nil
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

func (w *restartFakeWorker) Metrics(context.Context, string) ([]model.WorkerMetricEntry, error) {
	return nil, nil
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
		ID:       "n1",
		Kind:     model.NodeKindSSH,
		WorkRoot: "/workspaces",
		DataDir:  "/data",
		Enabled:  true,
		Status:   model.NodeStatusOnline,
	}
	if err := st.CreateNode(ctx, node); err != nil {
		t.Fatal(err)
	}
	fw := &restartFakeWorker{
		storageID: "stor-1",
		gpus:      []model.GPUInfo{{Index: 0, UUID: "gpu-0", MemoryTotalMB: 24000, MemoryFreeMB: 24000}},
	}
	c.transport.RegisterDirect(node, fw)

	if err := st.CreateBatch(ctx, &model.Batch{ID: "low", NotifyOn: model.NotifyEveryJob}); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateBatch(ctx, &model.Batch{ID: "high", Priority: 100}); err != nil {
		t.Fatal(err)
	}
	jobA := &model.Job{ID: "job-a", BatchID: "low", Name: "train", Command: []string{"python", "train.py"}, WorkDir: workDir, GPUs: 1, Priority: -10}
	if err := st.CreateJob(ctx, jobA); err != nil {
		t.Fatal(err)
	}
	dep := &model.Job{ID: "job-dep", BatchID: "low", Name: "eval", Command: []string{"python", "eval.py"}, WorkDir: workDir, GPUs: 1, Priority: -10}
	if err := st.CreateJob(ctx, dep); err != nil {
		t.Fatal(err)
	}
	if err := st.AddJobDep(ctx, dep.ID, jobA.ID); err != nil {
		t.Fatal(err)
	}

	// First tick dispatches jobA.
	c.Tick(ctx)
	gotA, err := st.GetJob(ctx, jobA.ID)
	if err != nil || gotA.Status != model.JobStatusRunning || gotA.Attempt != 1 {
		t.Fatalf("expected jobA running attempt 1, got %+v (%v)", gotA, err)
	}
	firstExec := gotA.ExecutionID

	// Enqueue a much higher priority jobB competing for the exact same GPU.
	jobB := &model.Job{ID: "job-b", BatchID: "high", Name: "urgent", Command: []string{"python", "other.py"}, GPUs: 1, Priority: 100}
	if err := st.CreateJob(ctx, jobB); err != nil {
		t.Fatal(err)
	}

	// Update code on disk before requesting restart.
	if err := os.WriteFile(filepath.Join(workDir, "train.py"), []byte("v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	code, body := doJSONReq(t, http.MethodPost, api.URL+"/api/jobs/"+jobA.ID+"/restart", nil)
	if code != http.StatusAccepted {
		t.Fatalf("expected 202 from restart, got %d: %s", code, body)
	}
	if len(fw.cancelled) != 1 || fw.cancelled[0] != firstExec {
		t.Fatalf("expected cancel of %s, got %v", firstExec, fw.cancelled)
	}

	// GET /api/jobs/{id} reports restarting=true while stopping.
	code, body = doJSONReq(t, http.MethodGet, api.URL+"/api/jobs/"+jobA.ID, nil)
	if code != http.StatusOK {
		t.Fatalf("get job failed: %d %s", code, body)
	}
	var view model.Job
	if err := json.Unmarshal(body, &view); err != nil || !view.Restarting {
		t.Fatalf("expected restarting=true, got %+v (%v)", view, err)
	}

	// Worker finishes cancelling attempt 1; next tick must immediately re-sync and
	// launch attempt 2 of jobA ahead of jobB (priority 100).
	fw.completeCancelled(firstExec)
	c.Tick(ctx)

	gotA, err = st.GetJob(ctx, jobA.ID)
	if err != nil || gotA.Status != model.JobStatusRunning || gotA.Attempt != 2 || gotA.ExecutionID == firstExec || gotA.Priority != -10 || gotA.RetryBase != 1 {
		t.Fatalf("expected jobA running attempt 2 with preserved priority -10, got %+v (%v)", gotA, err)
	}
	gotB, err := st.GetJob(ctx, jobB.ID)
	if err != nil || gotB.Status != model.JobStatusQueued || gotB.ExecutionID != "" {
		t.Fatalf("higher priority jobB should not have stolen slot from restarting jobA: %+v (%v)", gotB, err)
	}
	gotDep, err := st.GetJob(ctx, dep.ID)
	if err != nil || gotDep.Status != model.JobStatusQueued {
		t.Fatalf("downstream dependent should stay queued across restart, got %+v (%v)", gotDep, err)
	}
	attempts, err := st.ListJobAttempts(ctx, jobA.ID)
	if err != nil || len(attempts) != 1 || attempts[0].Attempt != 1 || attempts[0].Status != model.JobStatusCancelled {
		t.Fatalf("expected attempt 1 preserved in history, got %+v (%v)", attempts, err)
	}
	if fw.syncFilesCount < 2 {
		t.Fatalf("expected code re-sync on restart, got syncFilesCount=%d", fw.syncFilesCount)
	}
	notifs, err := st.ListNotificationLogs(ctx, store.NotificationFilter{})
	if err != nil || len(notifs) != 0 {
		t.Fatalf("expected no notification on restart, got %+v (%v)", notifs, err)
	}
}

func TestRestartHoldsSlotDuringGPUCooldown(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	workDir := filepath.Join(dir, "proj")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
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

	node := &model.Node{ID: "n1", Kind: model.NodeKindLocal, DataDir: dir, Enabled: true, Status: model.NodeStatusOnline}
	if err := st.CreateNode(ctx, node); err != nil {
		t.Fatal(err)
	}
	fw := &restartFakeWorker{
		storageID: "stor-local",
		gpus:      []model.GPUInfo{{Index: 0, UUID: "gpu-0", MemoryTotalMB: 24000, MemoryFreeMB: 24000}},
	}
	c.transport.RegisterDirect(node, fw)

	if err := st.CreateBatch(ctx, &model.Batch{ID: "b1"}); err != nil {
		t.Fatal(err)
	}
	jobA := &model.Job{ID: "job-a", BatchID: "b1", Name: "train", Command: []string{"python", "train.py"}, WorkDir: workDir, GPUs: 1, Priority: 0}
	if err := st.CreateJob(ctx, jobA); err != nil {
		t.Fatal(err)
	}
	c.Tick(ctx)
	gotA, _ := st.GetJob(ctx, jobA.ID)
	firstExec := gotA.ExecutionID

	// Add a 0-GPU higher-priority job targeting the SAME workspace.
	jobCPU := &model.Job{ID: "job-cpu", BatchID: "b1", Name: "prep", Command: []string{"python", "prep.py"}, WorkDir: workDir, GPUs: 0, Priority: 50}
	if err := st.CreateJob(ctx, jobCPU); err != nil {
		t.Fatal(err)
	}

	if code, body := doJSONReq(t, http.MethodPost, api.URL+"/api/jobs/"+jobA.ID+"/restart", nil); code != http.StatusAccepted {
		t.Fatalf("restart failed: %d %s", code, body)
	}

	// Simulate GPU VRAM still appearing busy right after E1 exits.
	fw.mu.Lock()
	fw.gpus = []model.GPUInfo{{Index: 0, UUID: "gpu-0", MemoryTotalMB: 24000, MemoryUsedMB: 20000, MemoryFreeMB: 4000}}
	fw.mu.Unlock()
	fw.completeCancelled(firstExec)
	c.Tick(ctx)

	gotA, _ = st.GetJob(ctx, jobA.ID)
	gotCPU, _ := st.GetJob(ctx, jobCPU.ID)
	if gotA.Status != model.JobStatusQueued || gotCPU.Status != model.JobStatusQueued {
		t.Fatalf("expected both queued during GPU cooldown (slot held for jobA), got jobA=%s jobCPU=%s", gotA.Status, gotCPU.Status)
	}

	// Next tick: GPU VRAM clears; jobA must immediately launch while jobCPU waits.
	fw.mu.Lock()
	fw.gpus = []model.GPUInfo{{Index: 0, UUID: "gpu-0", MemoryTotalMB: 24000, MemoryUsedMB: 0, MemoryFreeMB: 24000}}
	fw.mu.Unlock()
	c.Tick(ctx)

	gotA, _ = st.GetJob(ctx, jobA.ID)
	gotCPU, _ = st.GetJob(ctx, jobCPU.ID)
	if gotA.Status != model.JobStatusRunning || gotA.Attempt != 2 {
		t.Fatalf("expected jobA running attempt 2 after VRAM cleared, got %+v", gotA)
	}
	if gotCPU.Status != model.JobStatusQueued {
		t.Fatalf("expected jobCPU still queued, got %+v", gotCPU)
	}
}

func TestRestartPausedBatchCancelOverrideAndValidation(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "controller.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	c := New(Config{DataDir: dir}, st, nil, nil, nil)
	defer c.notify.Close()
	api := httptest.NewServer(c.Handler())
	defer api.Close()

	node := &model.Node{ID: "n1", Kind: model.NodeKindLocal, DataDir: dir, Enabled: true, Status: model.NodeStatusOnline}
	if err := st.CreateNode(ctx, node); err != nil {
		t.Fatal(err)
	}
	fw := &restartFakeWorker{storageID: "stor-local"}
	c.transport.RegisterDirect(node, fw)

	if err := st.CreateBatch(ctx, &model.Batch{ID: "b1"}); err != nil {
		t.Fatal(err)
	}
	jobRun := &model.Job{ID: "j-run", BatchID: "b1", Name: "run", Command: []string{"true"}}
	jobQueued := &model.Job{ID: "j-q", BatchID: "b1", Name: "q", Command: []string{"true"}}
	jobDone := &model.Job{ID: "j-done", BatchID: "b1", Name: "done", Command: []string{"true"}, Status: model.JobStatusSucceeded}
	for _, j := range []*model.Job{jobRun, jobQueued, jobDone} {
		if err := st.CreateJob(ctx, j); err != nil {
			t.Fatal(err)
		}
	}

	// Unstarted queued and finished jobs cannot be restarted.
	if code, _ := doJSONReq(t, http.MethodPost, api.URL+"/api/jobs/"+jobQueued.ID+"/restart", nil); code != http.StatusConflict {
		t.Fatalf("expected 409 for queued job, got %d", code)
	}
	if code, _ := doJSONReq(t, http.MethodPost, api.URL+"/api/jobs/"+jobDone.ID+"/restart", nil); code != http.StatusConflict {
		t.Fatalf("expected 409 for finished job, got %d", code)
	}

	// Start j-run, then pause the batch so j-q stays paused.
	c.Tick(ctx)
	// j-q also has GPUs=0 and no workdir so both may start; keep test focused on paused batch by pausing before creating j-q2.
	if _, err := st.SetBatchPaused(ctx, "b1", true); err != nil {
		t.Fatal(err)
	}
	jobPaused := &model.Job{ID: "j-paused", BatchID: "b1", Name: "paused", Command: []string{"true"}}
	if err := st.CreateJob(ctx, jobPaused); err != nil {
		t.Fatal(err)
	}

	gotRun, _ := st.GetJob(ctx, jobRun.ID)
	exec1 := gotRun.ExecutionID
	if code, body := doJSONReq(t, http.MethodPost, api.URL+"/api/jobs/"+jobRun.ID+"/restart", nil); code != http.StatusAccepted {
		t.Fatalf("restart in paused batch failed: %d %s", code, body)
	}
	fw.completeCancelled(exec1)
	c.Tick(ctx)

	gotRun, _ = st.GetJob(ctx, jobRun.ID)
	if gotRun.Status != model.JobStatusRunning || gotRun.Attempt != 2 {
		t.Fatalf("restarted job in paused batch should run attempt 2, got %+v", gotRun)
	}
	gotPaused, _ := st.GetJob(ctx, jobPaused.ID)
	if gotPaused.Status != model.JobStatusQueued {
		t.Fatalf("other job in paused batch should remain queued, got %+v", gotPaused)
	}

	// Request restart, then override with cancel: job must end cancelled.
	exec2 := gotRun.ExecutionID
	if code, _ := doJSONReq(t, http.MethodPost, api.URL+"/api/jobs/"+jobRun.ID+"/restart", nil); code != http.StatusAccepted {
		t.Fatalf("second restart failed: %d", code)
	}
	if code, body := doJSONReq(t, http.MethodPost, api.URL+"/api/jobs/"+jobRun.ID+"/cancel", nil); code != http.StatusAccepted {
		t.Fatalf("cancel override failed: %d %s", code, body)
	}
	fw.completeCancelled(exec2)
	c.Tick(ctx)

	gotRun, _ = st.GetJob(ctx, jobRun.ID)
	if gotRun.Status != model.JobStatusCancelled || gotRun.Attempt != 2 {
		t.Fatalf("cancel should override pending restart, got %+v", gotRun)
	}
}

func TestRestartWhileSyncingAbortsStaleLaunch(t *testing.T) {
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

	node := &model.Node{ID: "n1", Kind: model.NodeKindSSH, WorkRoot: "/workspaces", DataDir: "/data", Enabled: true, Status: model.NodeStatusOnline}
	if err := st.CreateNode(ctx, node); err != nil {
		t.Fatal(err)
	}
	triggered := false
	fw := &restartFakeWorker{storageID: "stor-1"}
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

	if err := st.CreateBatch(ctx, &model.Batch{ID: "b1"}); err != nil {
		t.Fatal(err)
	}
	job := &model.Job{ID: "j-sync", BatchID: "b1", Name: "sync", Command: []string{"python", "train.py"}, WorkDir: workDir}
	if err := st.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}

	// First tick syncs stale files; restart arrives mid-sync and aborts Exec.
	c.Tick(ctx)
	if len(fw.started) != 0 {
		t.Fatalf("expected stale launch to be aborted, got %d starts", len(fw.started))
	}
	got, _ := st.GetJob(ctx, job.ID)
	if got.Status != model.JobStatusQueued || got.Attempt != 0 {
		t.Fatalf("expected job reset to queued attempt 0 for re-sync, got %+v", got)
	}

	// Second tick re-syncs fresh files and launches attempt 1.
	c.Tick(ctx)
	got, _ = st.GetJob(ctx, job.ID)
	if got.Status != model.JobStatusRunning || got.Attempt != 1 || len(fw.started) != 1 {
		t.Fatalf("expected job running attempt 1 after re-sync, got %+v starts=%d", got, len(fw.started))
	}
}

func TestRequeueYieldsToEqualPriorityPreservesDependentsAndBeatsLowerPriority(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "controller.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	c := New(Config{DataDir: dir}, st, nil, nil, nil)
	defer c.notify.Close()
	api := httptest.NewServer(c.Handler())
	defer api.Close()

	node := &model.Node{ID: "n1", Kind: model.NodeKindLocal, DataDir: dir, Enabled: true, Status: model.NodeStatusOnline}
	if err := st.CreateNode(ctx, node); err != nil {
		t.Fatal(err)
	}
	fw := &restartFakeWorker{
		storageID: "stor-local",
		gpus:      []model.GPUInfo{{Index: 0, UUID: "gpu-0", MemoryTotalMB: 24000, MemoryFreeMB: 24000}},
	}
	c.transport.RegisterDirect(node, fw)

	if err := st.CreateBatch(ctx, &model.Batch{ID: "b1", NotifyOn: model.NotifyEveryJob}); err != nil {
		t.Fatal(err)
	}
	jobA := &model.Job{ID: "job-a", BatchID: "b1", Name: "first", Command: []string{"true"}, GPUs: 1, Priority: 0, CreatedAt: 100}
	if err := st.CreateJob(ctx, jobA); err != nil {
		t.Fatal(err)
	}
	dep := &model.Job{ID: "job-dep", BatchID: "b1", Name: "eval", Command: []string{"true"}, GPUs: 1, Priority: 0, CreatedAt: 101}
	if err := st.CreateJob(ctx, dep); err != nil {
		t.Fatal(err)
	}
	if err := st.AddJobDep(ctx, dep.ID, jobA.ID); err != nil {
		t.Fatal(err)
	}

	c.Tick(ctx)
	gotA, _ := st.GetJob(ctx, jobA.ID)
	if gotA.Status != model.JobStatusRunning || gotA.Attempt != 1 {
		t.Fatalf("expected jobA running attempt 1, got %+v", gotA)
	}
	exec1 := gotA.ExecutionID

	// Add an equal-priority job created LATER and a lower-priority job created EARLIER.
	jobSame := &model.Job{ID: "job-same", BatchID: "b1", Name: "same", Command: []string{"true"}, GPUs: 1, Priority: 0, CreatedAt: 200}
	jobLow := &model.Job{ID: "job-low", BatchID: "b1", Name: "low", Command: []string{"true"}, GPUs: 1, Priority: -10, CreatedAt: 50}
	for _, j := range []*model.Job{jobSame, jobLow} {
		if err := st.CreateJob(ctx, j); err != nil {
			t.Fatal(err)
		}
	}

	code, body := doJSONReq(t, http.MethodPost, api.URL+"/api/jobs/"+jobA.ID+"/requeue", nil)
	if code != http.StatusAccepted {
		t.Fatalf("expected 202 from requeue, got %d: %s", code, body)
	}
	code, body = doJSONReq(t, http.MethodGet, api.URL+"/api/jobs/"+jobA.ID, nil)
	if code != http.StatusOK {
		t.Fatalf("get job failed: %d %s", code, body)
	}
	var view model.Job
	if err := json.Unmarshal(body, &view); err != nil || !view.Requeuing || view.Restarting {
		t.Fatalf("expected requeuing=true restarting=false, got %+v (%v)", view, err)
	}

	// Simulate GPU VRAM still busy for one tick after jobA exits; yield must persist
	// until another job actually takes the slot.
	fw.mu.Lock()
	fw.gpus = []model.GPUInfo{{Index: 0, UUID: "gpu-0", MemoryTotalMB: 24000, MemoryUsedMB: 20000, MemoryFreeMB: 4000}}
	fw.mu.Unlock()
	fw.completeCancelled(exec1)
	c.Tick(ctx)

	gotA, _ = st.GetJob(ctx, jobA.ID)
	gotSame, _ := st.GetJob(ctx, jobSame.ID)
	if gotA.Status != model.JobStatusQueued || gotSame.Status != model.JobStatusQueued {
		t.Fatalf("expected both queued during VRAM cooldown, got A=%s same=%s", gotA.Status, gotSame.Status)
	}

	// VRAM clears: equal-priority jobSame (created later) must beat yielded jobA!
	fw.mu.Lock()
	fw.gpus = []model.GPUInfo{{Index: 0, UUID: "gpu-0", MemoryTotalMB: 24000, MemoryUsedMB: 0, MemoryFreeMB: 24000}}
	fw.mu.Unlock()
	c.Tick(ctx)

	gotA, _ = st.GetJob(ctx, jobA.ID)
	gotSame, _ = st.GetJob(ctx, jobSame.ID)
	gotDep, _ := st.GetJob(ctx, dep.ID)
	if gotSame.Status != model.JobStatusRunning {
		t.Fatalf("expected equal-priority jobSame to take yielded GPU, got %+v", gotSame)
	}
	if gotA.Status != model.JobStatusQueued || gotA.Priority != 0 || gotA.RetryBase != 1 {
		t.Fatalf("expected jobA back in queue with priority 0 and retry_base 1, got %+v", gotA)
	}
	if gotDep.Status != model.JobStatusQueued {
		t.Fatalf("downstream dependent must stay queued across requeue, got %+v", gotDep)
	}
	notifs, _ := st.ListNotificationLogs(ctx, store.NotificationFilter{})
	if len(notifs) != 0 {
		t.Fatalf("expected no notification on requeue, got %+v", notifs)
	}

	// Once jobSame succeeds, jobA (P0) must still run before jobLow (P-10).
	fw.mu.Lock()
	sameExec := gotSame.ExecutionID
	fw.running = nil
	fw.completed = append(fw.completed, model.WorkerExecSummary{
		ExecutionID: sameExec,
		JobID:       jobSame.ID,
		ExitCode:    new(0),
		StartedAt:   model.NowUnix() - 1,
		FinishedAt:  model.NowUnix(),
	})
	fw.mu.Unlock()
	c.Tick(ctx)

	gotA, _ = st.GetJob(ctx, jobA.ID)
	gotLow, _ := st.GetJob(ctx, jobLow.ID)
	if gotA.Status != model.JobStatusRunning || gotA.Attempt != 2 {
		t.Fatalf("expected jobA (P0) to resume attempt 2 before jobLow (P-10), got %+v", gotA)
	}
	if gotLow.Status != model.JobStatusQueued {
		t.Fatalf("expected jobLow still queued, got %+v", gotLow)
	}
}

func TestRequeueRespectsPausedBatchAndCancelOverride(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "controller.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	c := New(Config{DataDir: dir}, st, nil, nil, nil)
	defer c.notify.Close()
	api := httptest.NewServer(c.Handler())
	defer api.Close()

	node := &model.Node{ID: "n1", Kind: model.NodeKindLocal, DataDir: dir, Enabled: true, Status: model.NodeStatusOnline}
	if err := st.CreateNode(ctx, node); err != nil {
		t.Fatal(err)
	}
	fw := &restartFakeWorker{storageID: "stor-local"}
	c.transport.RegisterDirect(node, fw)

	if err := st.CreateBatch(ctx, &model.Batch{ID: "b1"}); err != nil {
		t.Fatal(err)
	}
	job := &model.Job{ID: "j1", BatchID: "b1", Name: "run", Command: []string{"true"}}
	if err := st.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	if code, _ := doJSONReq(t, http.MethodPost, api.URL+"/api/jobs/j1/requeue", nil); code != http.StatusConflict {
		t.Fatalf("expected 409 for already-queued job, got %d", code)
	}

	c.Tick(ctx)
	if _, err := st.SetBatchPaused(ctx, "b1", true); err != nil {
		t.Fatal(err)
	}
	got, _ := st.GetJob(ctx, job.ID)
	exec1 := got.ExecutionID

	if code, body := doJSONReq(t, http.MethodPost, api.URL+"/api/jobs/j1/requeue", nil); code != http.StatusAccepted {
		t.Fatalf("requeue failed: %d %s", code, body)
	}
	fw.completeCancelled(exec1)
	c.Tick(ctx)

	got, _ = st.GetJob(ctx, job.ID)
	if got.Status != model.JobStatusQueued || got.ExecutionID != "" {
		t.Fatalf("requeued job in paused batch must remain queued, got %+v", got)
	}

	// Resume batch, let attempt 2 start, request requeue then override with cancel.
	if _, err := st.SetBatchPaused(ctx, "b1", false); err != nil {
		t.Fatal(err)
	}
	c.Tick(ctx)
	got, _ = st.GetJob(ctx, job.ID)
	exec2 := got.ExecutionID
	if code, _ := doJSONReq(t, http.MethodPost, api.URL+"/api/jobs/j1/requeue", nil); code != http.StatusAccepted {
		t.Fatalf("requeue attempt 2 failed: %d", code)
	}
	if code, _ := doJSONReq(t, http.MethodPost, api.URL+"/api/jobs/j1/cancel", nil); code != http.StatusAccepted {
		t.Fatalf("cancel override failed: %d", code)
	}
	fw.completeCancelled(exec2)
	c.Tick(ctx)

	got, _ = st.GetJob(ctx, job.ID)
	if got.Status != model.JobStatusCancelled {
		t.Fatalf("expected cancel to override pending requeue, got %+v", got)
	}
}
