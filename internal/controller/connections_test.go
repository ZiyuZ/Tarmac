package controller

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
	"github.com/ZiyuZ/Tarmac/internal/transport"
	"github.com/ZiyuZ/Tarmac/internal/worker"
)

func TestRememberNodeConnections(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	w, err := worker.NewServer(worker.Config{Token: "token", DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(w.Handler())
	defer srv.Close()
	open := func() *Controller {
		db, err := store.Open(filepath.Join(dir, "controller.db"))
		if err != nil {
			t.Fatal(err)
		}
		return New(Config{DataDir: dir}, db, nil, nil, nil)
	}
	closeController := func(c *Controller) {
		c.connecting.Wait()
		c.transport.DetachAll()
		c.notify.Close()
		if err := c.store.Close(); err != nil {
			t.Fatal(err)
		}
	}
	call := func(c *Controller, action string) {
		t.Helper()
		req := httptest.NewRequest("POST", "/api/nodes/worker/"+action, nil)
		rec := httptest.NewRecorder()
		c.Handler().ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%s: %s", action, rec.Body)
		}
	}
	c := open()
	for _, id := range []string{"worker", "never-started", "disabled"} {
		if err := c.store.CreateNode(ctx, &model.Node{ID: id, Kind: model.NodeKindDirect, Token: "token", WorkerURL: srv.URL, Enabled: id != "disabled", AutoConnect: id == "disabled"}); err != nil {
			t.Fatal(err)
		}
	}
	call(c, "start")
	call(c, "pause")
	node, err := c.store.GetNode(ctx, "worker")
	if err != nil {
		t.Fatal(err)
	}
	// A failed poll right before shutdown must not clear the user's intent.
	node.Status = model.NodeStatusOffline
	if err := c.store.UpdateNodeTelemetry(ctx, node); err != nil {
		t.Fatal(err)
	}
	closeController(c)

	c = open()
	c.Tick(ctx)
	c.connecting.Wait()
	c.Tick(ctx)
	node, err = c.store.GetNode(ctx, "worker")
	if err != nil || !node.AutoConnect || !node.Paused || node.Status != model.NodeStatusOnline {
		t.Fatal(node, err)
	}
	if _, ok := c.transport.Client(node.ID); !ok {
		t.Fatal("no restored worker")
	}
	for _, id := range []string{"never-started", "disabled"} {
		if _, ok := c.transport.Client(id); ok {
			t.Fatalf("unexpected connection to %s", id)
		}
	}
	call(c, "stop")
	closeController(c)

	c = open()
	defer closeController(c)
	c.Tick(ctx)
	c.connecting.Wait()
	if _, ok := c.transport.Client("worker"); ok {
		t.Fatal("restarted a manually stopped worker")
	}
	if n, err := c.store.GetNode(ctx, "worker"); err != nil || n.AutoConnect || !n.Paused || n.Status != model.NodeStatusOffline {
		t.Fatal(n, err)
	}
}

func TestStopCancelsBackgroundConnection(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), "controller.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.CreateNode(ctx, &model.Node{ID: "worker", Kind: model.NodeKindLocal, Enabled: true, AutoConnect: true}); err != nil {
		t.Fatal(err)
	}
	var attempts atomic.Int32
	started := make(chan struct{}, 1)
	tm := transport.NewManager(transport.ManagerConfig{LocalLauncher: func(ctx context.Context, _ *model.Node) (string, func() error, error) {
		attempts.Add(1)
		started <- struct{}{}
		<-ctx.Done()
		return "", nil, ctx.Err()
	}})
	c := New(Config{}, db, tm, nil, nil)
	defer c.notify.Close()
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	c.Tick(ctx)
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("missing background connection")
	}
	c.Tick(ctx)
	req := httptest.NewRequest(http.MethodPost, "/api/nodes/worker/stop", nil)
	rec := httptest.NewRecorder()
	c.Handler().ServeHTTP(rec, req)
	c.connecting.Wait()
	c.Tick(ctx)
	c.connecting.Wait()
	if rec.Code != http.StatusOK || ctx.Err() != nil || attempts.Load() != 1 {
		t.Fatal(rec.Code, ctx.Err(), attempts.Load())
	}
}

// The controller must keep polling a compatible worker until even the
// completed results have been acknowledged. No new dispatch can sneak in.
func TestWorkerUpgradeWaitsForAck(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var acks atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		done := acks.Load() >= 2
		switch r.URL.Path {
		case "/health":
			h := model.WorkerHealthResponse{PID: os.Getpid(), Version: "new", ProtocolVersion: model.WorkerProtocolVersion}
			if !done {
				h.Version = "old"
				h.CompletedCount = 1
			}
			json.NewEncoder(w).Encode(h)
		case "/status":
			status := model.WorkerStatusResponse{WorkerTime: model.NowUnix(), StorageID: "original"}
			if !done {
				status.Completed = []model.WorkerExecSummary{{JobID: "previous", ExecutionID: "finished"}}
			}
			json.NewEncoder(w).Encode(status)
		case "/ack/finished":
			if acks.Add(1) == 1 {
				http.Error(w, "try again", 503)
			}
		case "/resources":
			if r.Method != http.MethodGet || r.URL.Query().Get("storage_id") != "original" {
				t.Errorf("unexpected worker request: %s %s", r.Method, r.URL)
			}
			json.NewEncoder(w).Encode(model.ResourceList{Entries: []model.ResourceEntry{}})
		case "/resources/resolve":
			var req model.ResolveResourcesRequest
			if json.NewDecoder(r.Body).Decode(&req) != nil || req.StorageID != "original" || req.Project != "vision" {
				t.Errorf("unexpected resolution: %+v", req)
			}
			json.NewEncoder(w).Encode(model.ResourceResolution{Entries: []model.ResolvedResource{{
				ResourceEntry: model.ResourceEntry{Name: "images", Path: "/data/images"}, Project: req.Project, Kind: "managed",
			}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	node := &model.Node{ID: "local", Kind: model.NodeKindLocal, WorkerPort: srv.Listener.Addr().(*net.TCPAddr).Port, Token: "test", Enabled: true, AutoConnect: true}
	if err := db.CreateNode(ctx, node); err != nil {
		t.Fatal(err)
	}
	c := New(Config{Version: "new"}, db, nil, nil, nil)
	defer c.transport.DetachAll()
	defer c.notify.Close()
	tick := func() { c.Tick(ctx); c.connecting.Wait() }
	tick()
	for range 2 {
		tick()
		nodes, err := db.ListNodes(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if plan, why := c.matchNode(&model.Job{}, nodes, nil, nil); plan != nil || len(why) != 1 || why[0].Code != "upgrading" {
			t.Fatalf("unexpected dispatch during update: %+v %+v", plan, why)
		}
	}
	// The worker is still connected and protocol-compatible. Listing and
	// resolving must reach it, but mutations must wait for the new build.
	request := func(method, suffix string, want int) []byte {
		t.Helper()
		rec := httptest.NewRecorder()
		c.Handler().ServeHTTP(rec, httptest.NewRequest(method, "/api/nodes/local/resources"+suffix, nil))
		if rec.Code != want {
			t.Fatalf("%s %s during upgrade: got %d, want %d: %s", method, suffix, rec.Code, want, rec.Body)
		}
		return rec.Body.Bytes()
	}
	var result model.ResourceResolution
	body := request("GET", "/resolve?project=vision", 200)
	if json.Unmarshal(body, &result) != nil || len(result.Entries) != 1 || result.Entries[0].Path != "/data/images" {
		t.Fatalf("unexpected resolution during upgrade: %s", body)
	}
	request("GET", "?scope=shared", 200)
	request("GET", "/external", 200)
	ref := model.ExternalResource{Project: "vision", Name: "images", Path: "/other/images"}
	if err := c.registerReference(ctx, node, ref); !errors.Is(err, model.ErrAlreadyExists) {
		t.Fatalf("missed managed name conflict during upgrade: %v", err)
	}
	request("GET", "?scope=shared&path=file&download=1", 503)
	request("PUT", "?scope=shared&path=cache&mkdir=1", 503)
	request("DELETE", "?scope=shared&path=cache", 503)
	if acks.Load() != 2 {
		t.Fatalf("ack attempts: %d", acks.Load())
	}
	tick()
	tick()
	nodes, err := db.ListNodes(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if plan, why := c.matchNode(&model.Job{}, nodes, nil, nil); plan == nil || plan.storageID != "original" {
		t.Fatalf("dispatch did not resume: %+v %+v", plan, why)
	}
}
