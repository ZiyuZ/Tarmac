package worker

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestPurgeChecksScopeAndOwnership(t *testing.T) {
	base := t.TempDir()
	s, err := NewServer(Config{Token: "secret", DataDir: base})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(s.Handler())
	defer server.Close()
	dir := filepath.Join(base, "jobs", "b", "task")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, executionMarker), []byte("x2"), 0600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(base, "untouched")
	if err := os.WriteFile(outside, []byte("shared"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	req := model.WorkerPurgeRequest{BatchID: "b", JobName: "task", ExecutionIDs: []string{"x1"}, OutputDir: dir}
	send := func(token string, want int) model.WorkerPurgeResponse {
		t.Helper()
		res := doAuthReq(t, "POST", server.URL+"/purge", token, req)
		defer res.Body.Close()
		var out model.WorkerPurgeResponse
		if res.StatusCode != want {
			t.Fatalf("expected %d, got %d (%+v)", want, res.StatusCode, req)
		}
		if want == 200 {
			if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	send("", 401)
	send("secret", 409)
	req.ExecutionIDs = append(req.ExecutionIDs, "x2")
	req.JobName = ".."
	send("secret", 400)
	req.JobName = "task"
	req.OutputDir = filepath.Join(t.TempDir(), "jobs", "b", "task")
	send("secret", 403)
	req.OutputDir = dir
	client, err := s.clients.enroll("bob", false)
	if err != nil {
		t.Fatal(err)
	}
	send(client.Token, 403)
	alias := filepath.Join(base, "jobs", "alias")
	if err := os.Symlink(filepath.Dir(dir), alias); err != nil {
		t.Fatal(err)
	}
	req.BatchID = "alias"
	req.OutputDir = filepath.Join(alias, "task")
	send("secret", 409)
	req.BatchID = "b"
	req.OutputDir = dir
	s.mu.Lock()
	s.execs["active"] = &execution{req: model.WorkerExecRequest{OutputDir: dir}}
	s.mu.Unlock()
	send("secret", 409)
	s.mu.Lock()
	delete(s.execs, "active")
	s.mu.Unlock()
	req.DryRun = true
	if out := send("secret", 200); out.Bytes != 2 || out.Removed {
		t.Fatal(out)
	}
	req.DryRun = false
	lock, err := acquireLockFile(filepath.Join(dir, ".tarmac.lock"))
	if err != nil {
		t.Fatal(err)
	}
	send("secret", 409)
	releaseLockFile(lock)
	for range 2 {
		if out := send("secret", 200); !out.Removed {
			t.Fatal(out)
		}
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("task output still present", err)
	}
	if data, err := os.ReadFile(outside); err != nil || string(data) != "shared" {
		t.Fatal("followed symlink", err)
	}
}
