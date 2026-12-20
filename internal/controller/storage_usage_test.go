package controller

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestStorageOverview(t *testing.T) {
	env := setupTestController(t)
	registerAndStartLocalNode(t, env)
	url := env.baseURL + "/api/storage"
	ctx := t.Context()
	get := func(filter string) []model.StorageSnapshot {
		t.Helper()
		code, body := doJSONReq(t, "GET", url+filter, nil)
		var res struct {
			Snapshots []model.StorageSnapshot `json:"snapshots"`
		}
		if code != 200 || json.Unmarshal(body, &res) != nil || res.Snapshots == nil {
			t.Fatalf("get snapshots: %d %s", code, body)
		}
		return res.Snapshots
	}
	scan := func(node string, external bool, want int) model.StorageSnapshot {
		t.Helper()
		code, body := doJSONReq(t, "POST", url, map[string]any{"node": node, "external": external})
		if code != want {
			t.Fatalf("scan %q: %d %s", node, code, body)
		}
		var res model.StorageSnapshot
		if code == 200 && (json.Unmarshal(body, &res) != nil || res.ScannedAt == 0 || res.Jobs == nil || res.Resources == nil || res.Node != node || res.ExternalScanned != external) {
			t.Fatalf("invalid response: %s", body)
		}
		return res
	}
	if len(get("")) != 0 {
		t.Fatal("unexpected automatic scan")
	}
	if code, _ := doJSONReq(t, "POST", url, map[string]any{"path": "/tmp"}); code != 400 {
		t.Fatal(code)
	}
	scan("missing", false, 404)
	scan("", true, 400)
	if err := env.store.CreateNode(ctx, &model.Node{ID: "direct", Kind: model.NodeKindDirect}); err != nil {
		t.Fatal(err)
	}
	scan("direct", true, 400)
	scan("direct", false, 503)

	work := t.TempDir()
	purgeFile(t, filepath.Join(work, ".tarmac.toml"), "project = 'vision'")
	out := filepath.Join("jobs", "b", "b-0")
	seedArchiveBatch(t, env.store, "b", model.Job{Status: model.JobStatusSucceeded, AssignedNode: "local", ExecutionID: "done", OutputDir: out, Attempt: 1, WorkDir: work})
	purgeFile(t, filepath.Join(env.workerDir, out, ".tarmac-execution"), "done")
	purgeFile(t, filepath.Join(env.workerDir, out, "train.log"), "output")
	purgeFile(t, filepath.Join(env.workerDir, "resources/projects/vision/data"), "training")
	purgeFile(t, filepath.Join(env.workerDir, "resources/shared/cache"), "abc")
	purgeFile(t, filepath.Join(env.ctrlDir, "logs/b-0.log"), "123")
	purgeFile(t, filepath.Join(env.ctrlDir, "logs/b-0.attempt-1-test/b-0.log"), "456")
	purgeFile(t, filepath.Join(env.ctrlDir, "artifacts/b/b-0/a"), "78")
	external := filepath.Join(t.TempDir(), "weights")
	purgeFile(t, external, "weights")
	if err := env.store.SaveExternalResource(ctx, "local", model.ExternalResource{Project: "vision", Name: "weights", Path: external}); err != nil {
		t.Fatal(err)
	}
	if code, data := doJSONReq(t, "POST", env.baseURL+"/api/batches/b/archive", nil); code != 200 {
		t.Fatal(code, string(data))
	}
	controller := scan("", false, 200)
	if len(controller.Jobs) != 1 || len(controller.Resources) != 0 {
		t.Fatal(controller)
	}
	if j := controller.Jobs[0]; j.LogsBytes != 6 || j.ArtifactsBytes != 2 || j.Bytes != 8 || j.Project != "vision" || !j.Archived || j.Error != "" {
		t.Fatal(j)
	}
	node := scan("local", false, 200)
	if len(node.Jobs) != 1 || node.Jobs[0].Bytes != 10 || len(node.Resources) != 2 || len(node.Errors) > 0 {
		t.Fatal(node)
	}
	node = scan("local", true, 200)
	if len(node.Resources) != 3 || node.Resources[2].Scope != "external" || node.Resources[2].Bytes != 7 {
		t.Fatal(node)
	}
	if err := os.Remove(external); err != nil {
		t.Fatal(err)
	}
	if rows := get(""); len(rows) != 2 || rows[1].Resources[2].Bytes != 7 {
		t.Fatal(rows)
	}
	for _, id := range []string{"local", ""} {
		if rows := get("?node=" + id); len(rows) != 1 || rows[0].Node != id {
			t.Fatalf("wrong cached location %q: %+v", id, rows)
		}
	}
	for _, filter := range []string{"?job=b-0", "?batch=b"} {
		if rows := get(filter); len(rows) != 2 || len(rows[1].Resources) != 0 || len(rows[1].Jobs) != 1 {
			t.Fatal(rows)
		}
	}
	if len(get("?batch=none")) != 0 {
		t.Fatal("wrong batch")
	}
	if code, data := doJSONReq(t, "POST", env.baseURL+"/api/nodes/local/stop", nil); code != 200 {
		t.Fatal(code, string(data))
	}
	scan("local", false, 503)
	if rows := get(""); len(rows) != 2 || rows[1].Resources[2].Bytes != 7 {
		t.Fatal("offline scan replaced cache")
	}
	// Persisted snapshots survive controller restarts.
	restarted := New(Config{DataDir: env.ctrlDir}, env.store, nil, nil, nil)
	if len(restarted.storage.entries) != 2 || restarted.storage.entries["local"].snapshot.Resources[2].Bytes != 7 {
		t.Fatalf("persisted snapshots did not reload: %+v", restarted.storage.entries)
	}
	// Purging a batch removes its jobs from snapshots and marks them stale,
	// without wiping resource measurements.
	env.ctrl.storage.forgetBatch("b")
	if len(get("?batch=b")) != 0 {
		t.Fatal("retained purged batch")
	}
	if rows := get("?node=local"); len(rows) != 1 || !rows[0].Stale || len(rows[0].Jobs) != 0 || len(rows[0].Resources) != 3 {
		t.Fatalf("forgetBatch should keep resources and mark stale: %+v", rows)
	}
}

func TestStorageCacheCancellationAndInvalidation(t *testing.T) {
	var cache storageCache
	first := cache.begin("worker")
	if cache.begin("worker") != nil {
		t.Fatal("admitted concurrent scan")
	}
	snapshot := &model.StorageSnapshot{Node: "worker", ScannedAt: 1}
	if !cache.finish("worker", first, snapshot) {
		t.Fatal("lost scan")
	}
	cancelled := cache.begin("worker")
	if !cache.finish("worker", cancelled, nil) || cache.entries["worker"].snapshot != snapshot {
		t.Fatal("cancelled scan lost previous snapshot")
	}
	old := cache.begin("worker")
	cache.invalidate("worker")
	current := cache.begin("worker")
	if cache.finish("worker", old, snapshot) || cache.entries["worker"] != current.entry {
		t.Fatal("stale scan survived node change")
	}
	if !cache.finish("worker", current, &model.StorageSnapshot{Node: "worker", ScannedAt: 2}) {
		t.Fatal("current scan failed")
	}
	cache.markStale("worker")
	if !cache.entries["worker"].snapshot.Stale {
		t.Fatal("markStale did not set Stale flag")
	}
}
