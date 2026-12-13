//go:build !windows

package transport

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/worker"
)

func TestSSHReconnectNeverReplacesActiveOrUnauthenticatedWorker(t *testing.T) {
	dir := t.TempDir()
	commands := filepath.Join(dir, "commands")
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("COMMANDS", commands)
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte(`#!/bin/sh
echo "$*" >>"$COMMANDS"
printf 'listening\nabc  tarmac\n'
`), 0755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, token, hash          string
		running, queued, completed int
		drain                      bool
		wantErr                    string
	}{
		{"reuse", "ok", "abc", 1, 0, 0, false, ""},
		{"running", "ok", "def", 1, 0, 0, true, ""},
		{"queued", "ok", "def", 0, 1, 0, true, ""},
		{"collecting", "ok", "def", 0, 0, 1, true, ""},
		{"unverified", "wrong", "def", 0, 0, 0, false, "401"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(commands, nil, 0600); err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer ok" {
					w.WriteHeader(401)
					return
				}
				fmt.Fprintf(w, `{"protocol_version":%d,"pid":1234,"version":"dev","running_count":%d,"queued_count":%d,"completed_count":%d}`, model.WorkerProtocolVersion, tc.running, tc.queued, tc.completed)
			}))
			defer server.Close()
			m := NewManager(ManagerConfig{})
			node := &model.Node{ID: "test", SSHHost: "test", WorkerPort: 7701}
			client := NewHTTPWorkerClient(server.URL, tc.token, nil)
			mn := &managedNode{node: node, client: client}
			err := m.ensureSSHWorker(t.Context(), mn, "nonexistent", tc.hash)
			if mn.draining != tc.drain {
				t.Fatal("draining", mn.draining)
			}
			if (tc.wantErr == "" && err != nil) || (tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr))) {
				t.Fatal(err)
			}
			data, err := os.ReadFile(commands)
			if err != nil || strings.Count(string(data), "\n") != 1 || !strings.Contains(string(data), "/proc/net/tcp") {
				t.Fatalf("unexpected SSH commands %q, %v", data, err)
			}
		})
	}
}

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
