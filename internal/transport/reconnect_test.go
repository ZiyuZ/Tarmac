package transport

import (
	"net"
	"net/http/httptest"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/worker"
)

func TestReconnectLocalWorker(t *testing.T) {
	srv, err := worker.NewServer(worker.Config{DataDir: t.TempDir(), Token: "token"})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(srv.Handler())
	defer server.Close()
	n := &model.Node{ID: "local", Kind: model.NodeKindLocal, Token: "token", WorkerPort: server.Listener.Addr().(*net.TCPAddr).Port}
	m := NewManager(ManagerConfig{SelfBinary: "must-not-launch"})
	defer m.DetachAll()
	client, err := m.StartNode(t.Context(), n)
	if err != nil || client.BaseURL() != server.URL {
		t.Fatal(client, err)
	}
}
