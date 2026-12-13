package transport

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/worker"
)

func TestAskpassHelper(t *testing.T) {
	env, cleanup, err := PrepareAskpassEnv("/usr/bin/tarmac", "s3cr3t-pass")
	if err != nil {
		t.Fatalf("PrepareAskpassEnv: %v", err)
	}
	defer cleanup()

	var filePath string
	for _, kv := range env {
		if strings.HasPrefix(kv, AskpassFileEnv+"=") {
			filePath = strings.TrimPrefix(kv, AskpassFileEnv+"=")
		}
	}
	if filePath == "" {
		t.Fatalf("expected %s in env: %v", AskpassFileEnv, env)
	}

	t.Setenv(AskpassFileEnv, filePath)
	var out bytes.Buffer
	if err := RunAskpass(&out); err != nil {
		t.Fatalf("RunAskpass: %v", err)
	}
	if strings.TrimSpace(out.String()) != "s3cr3t-pass" {
		t.Fatalf("unexpected askpass output: %q", out.String())
	}

	cleanup()
	if _, err := os.Stat(filePath); !os.IsNotExist(err) {
		t.Fatalf("expected askpass file to be removed on cleanup")
	}
}

func TestManagerLocalNodeWithLauncher(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	srv, err := worker.NewServer(worker.Config{
		ListenAddr: "127.0.0.1:0",
		Token:      "tok-local",
		DataDir:    t.TempDir(),
		NvidiaSMI:  "/nonexistent",
		Version:    "v-test",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	srvCtx, srvCancel := context.WithCancel(ctx)
	go func() { _ = srv.Start(srvCtx) }()

	mgr := NewManager(ManagerConfig{
		Version: "v-test",
		LocalLauncher: func(ctx context.Context, node *model.Node) (string, func() error, error) {
			for i := 0; i < 100; i++ {
				addr := srv.ListenAddr()
				if addr != "" && !strings.HasSuffix(addr, ":0") {
					return "http://" + addr, func() error { srvCancel(); return nil }, nil
				}
				select {
				case <-ctx.Done():
					return "", nil, ctx.Err()
				case <-time.After(10 * time.Millisecond):
				}
			}
			return "http://" + srv.ListenAddr(), func() error { srvCancel(); return nil }, nil
		},
	})

	node := &model.Node{
		ID:    "local",
		Kind:  model.NodeKindLocal,
		Token: "tok-local",
	}
	client, err := mgr.StartNode(ctx, node)
	if err != nil {
		t.Fatalf("StartNode: %v", err)
	}
	h, err := client.Health(ctx)
	if err != nil {
		t.Fatalf("Health: %v", err)
	}
	if h.Version != "v-test" {
		t.Fatalf("unexpected version: %+v", h)
	}

	mgr.StopNode("local", true)
	if _, ok := mgr.Client("local"); ok {
		t.Fatalf("expected node to be removed after StopNode")
	}
}

func TestDirectWorkerRequiresSameProtocol(t *testing.T) {
	srv, err := worker.NewServer(worker.Config{Token: "token", DataDir: t.TempDir(), Version: "v1"})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(srv.Handler())
	defer server.Close()
	node := &model.Node{ID: "direct", Kind: model.NodeKindDirect, Token: "token", WorkerURL: server.URL}
	manager := NewManager(ManagerConfig{Version: "v2"})
	if _, err := manager.StartNode(t.Context(), node); err != nil {
		t.Fatal(err)
	}
	manager.DetachAll()
	incompatible := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"version":"v2","protocol_version":-1}`))
	}))
	defer incompatible.Close()
	node.WorkerURL = incompatible.URL
	if _, err := manager.StartNode(t.Context(), node); !errors.Is(err, errProtocolMismatch) {
		t.Fatalf("expected protocol mismatch, got %v", err)
	}
	if _, ok := manager.Client(node.ID); ok {
		t.Fatal("registered incompatible direct worker")
	}
}

func TestManagedUpgradePolicy(t *testing.T) {
	m := NewManager(ManagerConfig{Version: "v2"})
	for _, tc := range []struct {
		name           string
		protocol       int
		version        string
		active         int
		replace, drain bool
	}{
		{"current", model.WorkerProtocolVersion, "v2", 1, false, false},
		{"matching protocol, busy", model.WorkerProtocolVersion, "v1", 1, false, true},
		{"matching protocol, idle", model.WorkerProtocolVersion, "v1", 0, true, false},
		{"missing protocol", 0, "v2", 1, true, false},
		{"different protocol", model.WorkerProtocolVersion + 1, "v2", 1, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mn := &managedNode{}
			h := &model.WorkerHealthResponse{PID: 999, ProtocolVersion: tc.protocol, Version: tc.version, RunningCount: tc.active}
			replace, err := m.inspectManagedWorker(mn, h, false)
			if err != nil || replace != tc.replace || mn.draining != tc.drain {
				t.Fatal(replace, mn.draining, err)
			}
		})
	}
}
