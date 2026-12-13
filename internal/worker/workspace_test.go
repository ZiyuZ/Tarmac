package worker

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func workspaceRequest(s *Server, method, path string, body io.Reader) int {
	req := httptest.NewRequest(method, path, body)
	req.Header.Set("Authorization", "Bearer test")
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, req)
	return w.Code
}

func TestWorkspaceSyncProtectsRunningAndQueuedExecutions(t *testing.T) {
	root := t.TempDir()
	s, err := NewServer(Config{Token: "test", DataDir: root})
	if err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(root, "workspaces", "train")
	if err := os.MkdirAll(work, 0755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(work, "train.py")
	if err := os.WriteFile(marker, []byte("original"), 0644); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "alias")
	if err := os.Symlink(work, alias); err != nil {
		t.Skipf("no symlinks: %v", err)
	}
	s.execs["job"] = &execution{req: model.WorkerExecRequest{ExecutionID: "job", WorkDir: work}}
	plan := func(dir string) int {
		payload, _ := json.Marshal(model.SyncPlanRequest{DestDir: dir, Reset: true})
		return workspaceRequest(s, http.MethodPost, "/sync/plan", bytes.NewReader(payload))
	}
	apply := func(dir string) int {
		return workspaceRequest(s, http.MethodPost, "/sync/apply?dest_dir="+url.QueryEscape(dir), nil)
	}
	for _, queued := range []bool{false, true} {
		s.execs["job"].queued = queued
		for _, dir := range []string{work, alias, filepath.Dir(work), filepath.Join(alias, "new-child")} {
			for _, op := range []func(string) int{plan, apply} {
				if code := op(dir); code != http.StatusConflict {
					t.Fatalf("queued=%t path=%s status=%d, want 409", queued, dir, code)
				}
			}
		}
		if content, err := os.ReadFile(marker); err != nil || string(content) != "original" {
			t.Fatalf("active workspace changed: %s %v", content, err)
		}
		if _, err := os.Stat(filepath.Join(work, "new-child")); !os.IsNotExist(err) {
			t.Fatalf("created a directory in an active workspace: %v", err)
		}
	}
	if code := plan(work + "-2"); code != http.StatusOK {
		t.Fatalf("unrelated workspace blocked: %d", code)
	}
	s.execs["job"].done = true
	if code := plan(work); code != http.StatusOK {
		t.Fatalf("completed execution blocked reset: %d", code)
	}
}

func TestWorkspaceUploadExcludesExecWithoutBlockingStatus(t *testing.T) {
	root := t.TempDir()
	s, err := NewServer(Config{Token: "test", DataDir: root})
	if err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(root, "train")
	reader, writer := io.Pipe()
	defer writer.Close()
	done := make(chan int, 1)
	go func() {
		defer reader.Close()
		done <- workspaceRequest(s, http.MethodPost, "/sync/apply?dest_dir="+url.QueryEscape(work), reader)
	}()
	// A partial gzip header holds the handler inside its upload read.
	if _, err := writer.Write([]byte{0x1f}); err != nil {
		t.Fatal(err)
	}
	status := make(chan int, 1)
	go func() { status <- workspaceRequest(s, http.MethodGet, "/status", nil) }()
	select {
	case code := <-status:
		if code != http.StatusOK {
			t.Fatalf("status during upload: %d", code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("status blocked on sync")
	}
	workAlias := filepath.Join(root, "alias")
	if err := os.Symlink(work, workAlias); err != nil {
		t.Skipf("no symlinks: %v", err)
	}
	payload, _ := json.Marshal(model.WorkerExecRequest{
		StorageID:   s.storageID(""),
		ExecutionID: "train", JobID: "job", WorkDir: workAlias, OutputDir: filepath.Join(root, "out"), Command: []string{"true"},
	})
	if code := workspaceRequest(s, http.MethodPost, "/exec", bytes.NewReader(payload)); code != http.StatusConflict {
		t.Fatalf("exec started during sync: %d", code)
	}
	plan, _ := json.Marshal(model.SyncPlanRequest{DestDir: work, Reset: true})
	if code := workspaceRequest(s, http.MethodPost, "/sync/plan", bytes.NewReader(plan)); code != http.StatusConflict {
		t.Fatalf("reset permitted during upload: %d", code)
	}
	_ = writer.Close()
	if code := <-done; code != http.StatusBadRequest {
		t.Fatalf("incomplete upload: %d", code)
	}
	if code := workspaceRequest(s, http.MethodPost, "/sync/plan", bytes.NewReader(plan)); code != http.StatusOK {
		t.Fatalf("failed upload kept its reservation: %d", code)
	}
}
