package cli

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestTemporarySubmission(t *testing.T) {
	addr := startCLIEnv(t)
	run := func(args ...string) string { return runCLI(t, append([]string{"-a", addr}, args...)...) }
	reject := func(args ...string) {
		t.Helper()
		if Run(append([]string{"-a", addr}, args...), io.Discard, io.Discard) == 0 {
			t.Fatalf("accepted %v", args)
		}
	}
	get := func(id string) model.Batch {
		t.Helper()
		var out struct {
			Batch model.Batch `json:"batch"`
		}
		if err := json.Unmarshal([]byte(run("show", "--batch", id)), &out); err != nil {
			t.Fatal(err)
		}
		return out.Batch
	}
	run("run", "--batch", "quick", "--ephemeral", "--node", "absent", "--", "true")
	if get("quick").TTLSec != 3600 || !strings.Contains(run("status", "--batch", "quick", "-t"), "temporary") {
		t.Fatal("temporary status not returned")
	}
	run("run", "--batch", "quick", "--node", "absent", "--", "true")
	reject("run", "--batch", "quick", "--ttl", "30m", "--", "true")
	doc, err := parseBatchSubmitDoc([]byte(run("export", "quick")))
	if err != nil || doc.TTLSec != 3600 || len(doc.Jobs) != 2 {
		t.Fatal(doc, err)
	}
	run("edit", "--batch", "--ttl", "0", "quick")
	if get("quick").TTLSec != 0 {
		t.Fatal("TTL not cleared")
	}
	reject("run", "--batch", "quick", "--ephemeral", "--", "true")
	reject("run", "--ephemeral", "--ttl", "1h", "--", "true")
	for _, v := range []string{"0", "1.5s", "-1h", "invalid"} {
		reject("run", "--ttl", v, "--", "true")
	}
	path := filepath.Join(t.TempDir(), "batch.yaml")
	write := func(content string) {
		if err := os.WriteFile(path, []byte(content+"\njobs:\n  - name: probe\n    command: ['true']\n    node: absent\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("batch_id: file\nttl_sec: 600")
	reject("submit", "--ephemeral", path)
	run("submit", path)
	if get("file").TTLSec != 600 {
		t.Fatal("file retention lost")
	}
	write("batch_id: timed")
	run("submit", "--ttl", "2h", path)
	if get("timed").TTLSec != 7200 {
		t.Fatal("flag lost")
	}
	write("batch_id: negative\nttl_sec: -1")
	reject("submit", path)
}
