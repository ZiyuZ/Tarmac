package store

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "tarmac.db")
	s, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open(%q): %v", dbPath, err)
	}
	t.Cleanup(func() {
		_ = s.Close()
	})
	return s
}

func TestPaletteMigration(t *testing.T) {
	s := openTestStore(t)
	for _, tc := range []struct{ theme, light, dark, want string }{
		{"dark", "paper", "tokyo-night", "tokyo"},
		{"dark", "paper", "one-dark", "one"},
		{"dark", "sand", "slate", "default"},
		{"light", "paper", "tokyo-night", "default"},
		{"light", "sage", "one-dark", "one"},
		{"light", "sand", "tokyo-night", "tokyo"},
		{"light", "sand", "", "default"},
		{"dark", "", "", "default"},
	} {
		ui := map[string]any{
			"theme": tc.theme, "lang": "zh-CN", "metricsTransposed": true,
			"sort": map[string]any{"key": "loss", "ascending": false},
		}
		if tc.light != "" {
			ui["lightPalette"] = tc.light
		}
		if tc.dark != "" {
			ui["darkPalette"] = tc.dark
		}
		raw, err := json.Marshal(ui)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.SetSettings(t.Context(), map[string]string{"ui": string(raw)}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(dropPurge + "PRAGMA user_version = 5"); err != nil {
			t.Fatal(err)
		}
		delete(ui, "lightPalette")
		delete(ui, "darkPalette")
		ui["palette"] = tc.want
		// A second startup must not rewrite the migrated choice.
		for range 2 {
			if err := initOrValidateSchema(s.db, "test"); err != nil {
				t.Fatal(err)
			}
			settings, err := s.GetSettings(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]any
			if err := json.Unmarshal([]byte(settings["ui"]), &got); err != nil || !reflect.DeepEqual(got, ui) {
				t.Fatalf("migration %+v: got %s, want %v, error %v", tc, settings["ui"], ui, err)
			}
		}
	}
}

func TestStorePragmas(t *testing.T) {
	s := openTestStore(t)

	var journalMode string
	if err := s.DB().QueryRow("PRAGMA journal_mode;").Scan(&journalMode); err != nil {
		t.Fatalf("PRAGMA journal_mode: %v", err)
	}
	if journalMode != "wal" {
		t.Fatalf("expected journal_mode=wal, got %q", journalMode)
	}

	var fk int
	if err := s.DB().QueryRow("PRAGMA foreign_keys;").Scan(&fk); err != nil {
		t.Fatalf("PRAGMA foreign_keys: %v", err)
	}
	if fk != 1 {
		t.Fatalf("expected foreign_keys=1, got %d", fk)
	}
}

func TestNodeCRUD(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	n := &model.Node{
		ID:         "gpu-01",
		Kind:       model.NodeKindSSH,
		SSHHost:    "gpu-01.internal",
		SSHUser:    "ubuntu",
		WorkRoot:   "/home/ubuntu/tarmac/workspaces",
		DataDir:    "/home/ubuntu/.local/share/tarmac",
		Priority:   10,
		IsDefault:  true,
		Enabled:    true,
		Tags:       []string{"4090", "dataset-a"},
		Env:        map[string]string{"DATA_ROOT": "/data"},
		Token:      "secret-token",
		WorkerPort: 7701,
		Status:     model.NodeStatusOnline,
	}
	if err := s.CreateNode(ctx, n); err != nil {
		t.Fatalf("CreateNode: %v", err)
	}
	if err := s.CreateNode(ctx, n); !errors.Is(err, model.ErrAlreadyExists) {
		t.Fatalf("expected ErrAlreadyExists, got %v", err)
	}

	got, err := s.GetNode(ctx, "gpu-01")
	if err != nil {
		t.Fatalf("GetNode: %v", err)
	}
	if got.SSHHost != "gpu-01.internal" || !got.IsDefault || len(got.Tags) != 2 || got.Env["DATA_ROOT"] != "/data" {
		t.Fatalf("unexpected node: %+v", got)
	}

	got.Paused = true
	got.Status = model.NodeStatusOffline
	if err := s.UpdateNode(ctx, got); err != nil {
		t.Fatalf("UpdateNode: %v", err)
	}

	list, err := s.ListNodes(ctx)
	if err != nil {
		t.Fatalf("ListNodes: %v", err)
	}
	if len(list) != 1 || !list[0].Paused {
		t.Fatalf("unexpected node list: %+v", list)
	}

	if err := s.DeleteNode(ctx, "gpu-01"); err != nil {
		t.Fatalf("DeleteNode: %v", err)
	}
	if _, err := s.GetNode(ctx, "gpu-01"); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestBatchAndJobCRUD(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	b1 := &model.Batch{
		ID:          "batch-1",
		ProjectDir:  "/tmp/proj",
		OnFailure:   model.OnFailureStopBatch,
		NotifyOn:    model.NotifySmart,
		NotifierRef: "paseo",
	}
	if err := s.CreateBatch(ctx, b1); err != nil {
		t.Fatalf("CreateBatch: %v", err)
	}

	b2 := &model.Batch{ID: "batch-2", Archived: true}
	if err := s.CreateBatch(ctx, b2); err != nil {
		t.Fatalf("CreateBatch b2: %v", err)
	}

	archivedFalse := false
	active, err := s.ListBatches(ctx, &archivedFalse)
	if err != nil {
		t.Fatalf("ListBatches: %v", err)
	}
	if len(active) != 1 || active[0].ID != "batch-1" {
		t.Fatalf("unexpected active batches: %+v", active)
	}

	exitZero := 0
	percent := 10.0
	j1 := &model.Job{
		ID:          "job-1",
		BatchID:     "batch-1",
		Name:        "train-a",
		Command:     []string{"python", "train.py"},
		GPUs:        1,
		MaxRetries:  2,
		Env:         map[string]string{"LR": "1e-4"},
		RequireTags: []string{"4090"},
	}
	if err := s.CreateJob(ctx, j1); err != nil {
		t.Fatalf("CreateJob: %v", err)
	}

	// Duplicate (batch_id, name) must fail.
	dup := &model.Job{
		ID:      "job-dup",
		BatchID: "batch-1",
		Name:    "train-a",
		Command: []string{"echo", "hi"},
	}
	if err := s.CreateJob(ctx, dup); !errors.Is(err, model.ErrAlreadyExists) {
		t.Fatalf("expected ErrAlreadyExists on duplicate (batch_id, name), got %v", err)
	}

	j1.Status = model.JobStatusSucceeded
	j1.ExitCode = &exitZero
	j1.Progress = &model.JobProgress{Percent: &percent, StageProgress: model.StageProgress{Stage: "process", Current: new(int64(1)), Total: new(int64(10))}}
	j1.Artifacts = []model.ArtifactInfo{{Path: "metrics.json", SizeBytes: 128}}
	j1.SyncSummary = &model.SyncSummary{Uploaded: []string{"train.py"}, Deleted: []string{"old.py"}}
	if err := s.UpdateJob(ctx, j1); err != nil {
		t.Fatalf("UpdateJob: %v", err)
	}

	got, err := s.GetJobByBatchAndName(ctx, "batch-1", "train-a")
	if err != nil {
		t.Fatalf("GetJobByBatchAndName: %v", err)
	}
	if got.Status != model.JobStatusSucceeded || got.ExitCode == nil || *got.ExitCode != 0 || got.Progress == nil || got.Progress.Stage != "process" || got.Progress.Percent == nil || *got.Progress.Percent != 10.0 {
		t.Fatalf("unexpected job: %+v", got)
	}
	if got.SyncSummary == nil || len(got.SyncSummary.Uploaded) != 1 || got.SyncSummary.Uploaded[0] != "train.py" || len(got.SyncSummary.Deleted) != 1 {
		t.Fatalf("unexpected SyncSummary: %+v", got.SyncSummary)
	}

	// Deleting batch-1 should cascade to job-1.
	if _, err := s.db.ExecContext(ctx, "DELETE FROM batches WHERE id=?", "batch-1"); err != nil {
		t.Fatalf("DeleteBatch: %v", err)
	}
	if _, err := s.GetJob(ctx, "job-1"); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("expected job-1 to be cascade-deleted, got %v", err)
	}
}

func TestJobDepsCycleDetection(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	if err := s.CreateBatch(ctx, &model.Batch{ID: "b1"}); err != nil {
		t.Fatalf("CreateBatch: %v", err)
	}
	for _, id := range []string{"A", "B", "C", "D"} {
		if err := s.CreateJob(ctx, &model.Job{
			ID:      id,
			BatchID: "b1",
			Name:    "job-" + id,
			Command: []string{"echo", id},
		}); err != nil {
			t.Fatalf("CreateJob %s: %v", id, err)
		}
	}

	// Self-loop.
	if err := s.AddJobDep(ctx, "A", "A"); !errors.Is(err, model.ErrCycleDetected) {
		t.Fatalf("expected ErrCycleDetected on self-loop, got %v", err)
	}

	// Diamond DAG: B -> A, C -> A, D -> B, D -> C.
	if err := s.AddJobDep(ctx, "B", "A"); err != nil {
		t.Fatalf("AddJobDep B->A: %v", err)
	}
	if err := s.AddJobDep(ctx, "C", "A"); err != nil {
		t.Fatalf("AddJobDep C->A: %v", err)
	}
	if err := s.AddJobDep(ctx, "D", "B"); err != nil {
		t.Fatalf("AddJobDep D->B: %v", err)
	}
	if err := s.AddJobDep(ctx, "D", "C"); err != nil {
		t.Fatalf("AddJobDep D->C: %v", err)
	}

	// Cycle: A -> D would create A -> D -> B -> A.
	if err := s.AddJobDep(ctx, "A", "D"); !errors.Is(err, model.ErrCycleDetected) {
		t.Fatalf("expected ErrCycleDetected on A->D, got %v", err)
	}

	deps, err := s.ListJobDeps(ctx, "D")
	if err != nil {
		t.Fatalf("ListJobDeps: %v", err)
	}
	if len(deps) != 2 || deps[0] != "B" || deps[1] != "C" {
		t.Fatalf("unexpected deps for D: %v", deps)
	}

	dependents, err := s.ListJobDependents(ctx, "A")
	if err != nil {
		t.Fatalf("ListJobDependents: %v", err)
	}
	if len(dependents) != 2 || dependents[0] != "B" || dependents[1] != "C" {
		t.Fatalf("unexpected dependents for A: %v", dependents)
	}
}

func TestMetricsAndNotifiers(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	_ = s.CreateBatch(ctx, &model.Batch{ID: "b1"})
	_ = s.CreateJob(ctx, &model.Job{ID: "j1", BatchID: "b1", Name: "j1", Command: []string{"true"}, Attempt: 1, ExecutionID: "run"})

	s1, s2 := 1.0, 2.0
	if err := s.InsertJobMetric(ctx, &model.JobMetric{
		JobID:       "j1",
		ExecutionID: "run",
		ReportIndex: 1,
		Step:        &s1,
		Metrics:     map[string]float64{"loss": 0.5},
	}); err != nil {
		t.Fatalf("InsertJobMetric 1: %v", err)
	}
	m2 := &model.JobMetric{
		JobID:       "j1",
		ExecutionID: "run",
		ReportIndex: 2,
		Step:        &s2,
		Message:     "epoch 2 done",
		Metrics:     map[string]float64{"loss": 0.25},
	}
	if err := s.InsertJobMetric(ctx, m2); err != nil {
		t.Fatalf("InsertJobMetric 2: %v", err)
	}

	all, err := s.ListJobMetrics(ctx, "j1", 0)
	if err != nil || len(all) != 2 {
		t.Fatalf("ListJobMetrics(0): len=%d err=%v", len(all), err)
	}
	tail, err := s.ListJobMetrics(ctx, "j1", all[0].ID)
	if err != nil || len(tail) != 1 || *tail[0].Step != 2.0 || tail[0].Message != "epoch 2 done" {
		t.Fatalf("ListJobMetrics(afterID): %+v err=%v", tail, err)
	}

	// Notifiers
	n := &model.Notifier{
		Name:    "webhook-default",
		Kind:    model.NotifierKindWebhook,
		Config:  model.NotifierConfig{URL: "https://example.com/hook"},
		Enabled: true,
	}
	if err := s.UpsertNotifier(ctx, n); err != nil {
		t.Fatalf("UpsertNotifier: %v", err)
	}
	gotN, err := s.GetNotifier(ctx, "webhook-default")
	if err != nil || gotN.Config.URL != "https://example.com/hook" {
		t.Fatalf("GetNotifier: %+v err=%v", gotN, err)
	}
	if err := s.DeleteNotifier(ctx, "webhook-default"); err != nil {
		t.Fatalf("DeleteNotifier: %v", err)
	}

	// Notification logs
	if err := s.InsertNotificationLog(ctx, &model.NotificationLog{
		BatchID:      "b1",
		NotifierName: "webhook-default",
		EventType:    "batch_summary",
		Status:       "sent",
		Payload:      `{"ok":true}`,
	}); err != nil {
		t.Fatalf("InsertNotificationLog: %v", err)
	}
	logs, err := s.ListNotificationLogs(ctx, NotificationFilter{BatchID: "b1", Limit: 10})
	if err != nil || len(logs) != 1 {
		t.Fatalf("ListNotificationLogs: %+v err=%v", logs, err)
	}

	// Node usage
	if err := s.AppendNodeUsage(ctx, &model.NodeUsage{
		NodeID: "gpu-01", CPUPercent: 12.5, MemUsedMB: 1024, MemTotalMB: 16384,
		GPUUtilAvg: 50, VRAMUsedMB: 4000, VRAMTotalMB: 24564, CreatedAt: 100,
	}); err != nil {
		t.Fatalf("AppendNodeUsage 1: %v", err)
	}
	if err := s.AppendNodeUsage(ctx, &model.NodeUsage{
		NodeID: "gpu-01", CPUPercent: 25.0, MemUsedMB: 2048, MemTotalMB: 16384, CreatedAt: 200,
	}); err != nil {
		t.Fatalf("AppendNodeUsage 2: %v", err)
	}
	usage, err := s.ListNodeUsage(ctx, "gpu-01", 150)
	if err != nil || len(usage) != 1 || usage[0].CPUPercent != 25.0 {
		t.Fatalf("ListNodeUsage: %+v err=%v", usage, err)
	}
}

func TestOpenIncompatibleSchemaFails(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy.sqlite")
	s, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open fresh db: %v", err)
	}
	// Simulate an older/mismatched schema version.
	if _, err := s.db.Exec(`PRAGMA user_version = 0;`); err != nil {
		t.Fatalf("reset user_version: %v", err)
	}
	_ = s.Close()

	_, err = Open(dbPath)
	if err == nil {
		t.Fatalf("expected incompatible schema error, got nil")
	}
	if !strings.Contains(err.Error(), dbPath) || !strings.Contains(err.Error(), "remove or rename") {
		t.Fatalf("expected db path and actionable hint in error, got: %v", err)
	}
}

func TestMigrateNodeConnectionIntent(t *testing.T) {
	s := openTestStore(t)
	ctx := t.Context()
	for _, status := range []model.NodeStatus{model.NodeStatusOnline, model.NodeStatusStarting, model.NodeStatusOffline, model.NodeStatusError} {
		if err := s.CreateNode(ctx, &model.Node{ID: string(status), Kind: model.NodeKindSSH, Enabled: true, Paused: true, Status: status}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.Exec(dropNodeConnection + "PRAGMA user_version=9;"); err != nil {
		t.Fatal(err)
	}
	if err := initOrValidateSchema(s.db, "test"); err != nil {
		t.Fatal(err)
	}
	nodes, err := s.ListNodes(ctx)
	if err != nil || len(nodes) != 4 {
		t.Fatal(nodes, err)
	}
	for _, node := range nodes {
		want := node.Status == model.NodeStatusOnline || node.Status == model.NodeStatusStarting
		if node.AutoConnect != want || !node.Paused {
			t.Fatalf("%s: auto_connect=%v, paused=%v", node.ID, node.AutoConnect, node.Paused)
		}
	}
}

func TestBatchPauseMigrationAndRestart(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "v10.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.CreateBatch(ctx, &model.Batch{ID: "demo"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(dropBatchPause + "PRAGMA user_version=10;"); err != nil {
		t.Fatal(err)
	}
	if err := initOrValidateSchema(s.db, path); err != nil {
		t.Fatal(err)
	}
	if b, err := s.GetBatch(ctx, "demo"); err != nil || b.Paused {
		t.Fatal(b, err)
	}
	if _, err := s.SetBatchPaused(ctx, "demo", true); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if b, err := db.GetBatch(ctx, "demo"); err != nil || !b.Paused {
		t.Fatal(b, err)
	}
	if _, err := db.SetBatchPaused(ctx, "missing", true); !errors.Is(err, model.ErrNotFound) {
		t.Fatal(err)
	}
	if err := db.CreateBatch(ctx, &model.Batch{ID: "archived", Archived: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SetBatchPaused(ctx, "archived", true); !errors.Is(err, model.ErrConflict) {
		t.Fatal(err)
	}
}

func TestListAssignedExecutions(t *testing.T) {
	db := openTestStore(t)
	ctx := t.Context()
	if err := db.CreateBatch(ctx, &model.Batch{ID: "b"}); err != nil {
		t.Fatal(err)
	}
	for _, j := range []model.Job{
		{ID: "running", Status: model.JobStatusRunning},
		{ID: "syncing", Status: model.JobStatusSyncing},
		{ID: "queued", Status: model.JobStatusQueued},
		{ID: "collecting", Status: model.JobStatusCollecting},
		{ID: "done", Status: model.JobStatusSucceeded},
		{ID: "other", Status: model.JobStatusRunning, AssignedNode: "other"},
		{ID: "waiting", Status: model.JobStatusQueued},
	} {
		j.BatchID, j.Name, j.Command = "b", j.ID, []string{"true"}
		if j.AssignedNode == "" {
			j.AssignedNode = "n"
		}
		if j.ID != "waiting" {
			j.ExecutionID = "exec-" + j.ID
		}
		if err := db.CreateJob(ctx, &j); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.ListAssignedExecutions(ctx, "n")
	want := []AssignedExecution{{"queued", "exec-queued"}, {"syncing", "exec-syncing"}, {"running", "exec-running"}, {"collecting", "exec-collecting"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("assignments=%v, err=%v", got, err)
	}
}
