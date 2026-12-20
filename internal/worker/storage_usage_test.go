package worker

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestStorageScanRunningAndExternal(t *testing.T) {
	base := t.TempDir()
	s, err := NewServer(Config{Token: "secret", DataDir: base})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()
	output := filepath.Join(base, "jobs", "batch", "train")
	managed := filepath.Join(base, "resources")
	external := t.TempDir()
	put := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put(filepath.Join(output, executionMarker), "run2")
	put(filepath.Join(output, "checkpoint"), "cache")
	put(filepath.Join(managed, "projects", "vision", "model"), "model")
	put(filepath.Join(managed, "projects", "vision", "cache", "shard"), "01234567")
	put(filepath.Join(managed, "shared", "data", "data"), "set")
	put(filepath.Join(external, "part", "f"), "abcdef")
	if err := os.Symlink(external, filepath.Join(output, "alias")); err != nil {
		t.Fatal(err)
	}
	s.execs["run2"] = &execution{req: model.WorkerExecRequest{OutputDir: output}}
	target := model.StorageTarget{JobID: "j", BatchID: "batch", JobName: "train", OutputDir: output, StorageID: s.storageID(""), ExecutionIDs: []string{"run1", "run2"}}
	req := model.WorkerStorageRequest{StorageID: s.storageID(""), Outputs: []model.StorageTarget{target, target}, External: []model.ExternalResource{
		{Name: "nested", Path: filepath.Join(external, "part")},
		{Name: "main", Path: external},
		{Name: "duplicate", Path: external},
		{Name: "inside", Path: filepath.Join(managed, "shared")},
		{Name: "missing", Path: filepath.Join(t.TempDir(), "absent")},
	}}
	send := func(token string, want int) model.WorkerStorageResponse {
		t.Helper()
		resp := doAuthReq(t, "POST", srv.URL+"/storage", token, req)
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("want %d, got %d", want, resp.StatusCode)
		}
		var out model.WorkerStorageResponse
		if want == 200 {
			if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	send("", 401)
	out := send("secret", 200)
	if len(out.Errors) != 0 || out.Outputs["j"].Bytes != 9 || out.Outputs["j"].Error != "" {
		t.Fatal(out)
	}
	got := map[string]model.StorageResource{}
	for _, r := range out.Resources {
		got[r.Scope+":"+r.Project+":"+r.Name] = r
	}
	if r := got["project:vision:model"]; r.Bytes != 5 || r.IsDir {
		t.Fatalf("vision/model: %+v", r)
	}
	if r := got["project:vision:cache"]; r.Bytes != 8 || !r.IsDir {
		t.Fatalf("vision/cache: %+v", r)
	}
	if r := got["shared::data"]; r.Bytes != 3 || !r.IsDir {
		t.Fatalf("shared/data: %+v", r)
	}
	if r := got["external::main"]; r.Bytes != 6 || r.Scope != "external" || !r.IsDir {
		t.Fatalf("external/main: %+v", r)
	}
	for _, name := range []string{"nested", "duplicate", "inside", "missing"} {
		if r := got["external::"+name]; r.Bytes != 0 || r.Error == "" {
			t.Fatalf("%s: %+v", name, r)
		}
	}
	req.External = nil
	// A broken project root must not turn into a zero-byte measurement
	// or suppress valid shared resources and job outputs.
	if err := os.Rename(filepath.Join(managed, "projects"), filepath.Join(managed, "original")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, filepath.Join(managed, "projects")); err != nil {
		t.Fatal(err)
	}
	if r := send("secret", 200); r.Errors["project"] == "" || len(r.Errors) != 1 || len(r.Resources) != 1 || r.Resources[0].Name != "data" || r.Outputs["j"].Bytes != 9 {
		t.Fatal(r)
	}
	req.Outputs = req.Outputs[:1]
	req.Outputs[0].ExecutionIDs = []string{"run1"}
	if report := send("secret", 200); report.Outputs["j"].Error == "" || len(report.Resources) != 1 {
		t.Fatal(report)
	}
	req.Outputs[0] = target
	req.Outputs[0].StorageID = "previous"
	if report := send("secret", 200); report.Outputs["j"].Error == "" {
		t.Fatal(report)
	}
	req.StorageID = "previous"
	send("secret", 409)
	client, err := s.clients.enroll("test", false)
	if err != nil {
		t.Fatal(err)
	}
	req.StorageID = s.storageID("test")
	req.Outputs[0] = target
	req.Outputs[0].StorageID = req.StorageID
	if report := send(client.Token, 200); report.Outputs["j"].Error == "" || len(report.Resources) > 0 {
		t.Fatal(report)
	}
	req.External = []model.ExternalResource{{Name: "outside", Path: external}}
	send(client.Token, 403)
	if data, err := os.ReadFile(filepath.Join(output, "checkpoint")); err != nil || string(data) != "cache" {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(output, ".tarmac.lock")); !os.IsNotExist(err) {
		t.Fatalf("scan created lock: %v", err)
	}
}
