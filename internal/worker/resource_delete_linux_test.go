package worker

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestDeleteSourceBoundaries(t *testing.T) {
	s, err := NewServer(Config{Token: "secret", DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	data := t.TempDir()
	file := filepath.Join(data, "features")
	if err := os.WriteFile(file, []byte("data"), 0600); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(data, "alias")
	if err := os.Symlink(file, alias); err != nil {
		t.Fatal(err)
	}
	req := model.DeleteSourceRequest{StorageID: s.storageID(""), Reference: model.ExternalResource{Project: "vision", Name: "train", Path: file, Token: "generation"}}
	send := func(token string, want int) model.DeleteSourceResponse {
		t.Helper()
		buf, err := json.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/resources/delete-source", bytes.NewReader(buf))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: %d: %s", req.Reference.Path, w.Code, w.Body)
		}
		var resp model.DeleteSourceResponse
		if want == 200 && json.Unmarshal(w.Body.Bytes(), &resp) != nil {
			t.Fatal(w.Body)
		}
		return resp
	}
	client, err := s.clients.enroll("enrolled", false)
	if err != nil {
		t.Fatal(err)
	}
	send(client.Token, 403)
	req.Protected = []string{alias}
	send("secret", 409)
	req.Protected = nil
	req.Reference.Path = alias
	send("secret", 400)
	req.Reference.Path = s.cfg.DataDir
	send("secret", 409)
	req.Reference.Path = file
	preview := send("secret", 200)
	if preview.IsDir || preview.Removed || preview.SourceToken == "" {
		t.Fatal(preview)
	}
	req.SourceToken = preview.SourceToken
	// An active job in the same project that does NOT use this source allows deletion preview/removal,
	// whereas one referencing this path blocks deletion.
	s.execs["busy"] = &execution{req: model.WorkerExecRequest{
		JobID:   "j-busy",
		Project: "vision",
		Command: []string{"python", "train.py", "--features", file},
	}}
	send("secret", 409)
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
	s.execs["busy"].req.Command = []string{"python", "train.py", "--features", filepath.Join(data, "unrelated")}
	if !send("secret", 200).Removed {
		t.Fatal("missing deletion confirmation")
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
