package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestCLILogFiltersEndToEnd(t *testing.T) {
	controller := startCLIEnv(t)
	dir := t.TempDir()
	first := "plain log\nERROR first error\n"
	record := func(logger, message string) string {
		return `{"tarmac_log":1,"level":"ERROR","logger":"` + logger + `","message":"` + message + `"}` + "\n"
	}
	long := record("train", strings.Repeat("中文", 12000))
	last := record("train", "done")
	other := record("val", "validation")
	content := first + long + other + last + "ordinary output\n"
	if err := os.WriteFile(filepath.Join(dir, "fixture.log"), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	out := runCLI(t, "run", "-a", controller, "--work-dir", dir, "--", "cat", "fixture.log")
	var job model.Job
	if err := json.Unmarshal([]byte(out), &job); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); ; {
		if strings.Contains(runCLI(t, "show", "-a", controller, job.ID), `"status": "succeeded"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("log job did not succeed")
		}
		time.Sleep(25 * time.Millisecond)
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, content},
		{[]string{"--tail", "0"}, ""},
		{[]string{"--offset", strconv.Itoa(len(first))}, content[len(first):]},
		{[]string{"--tail", "1", "--level", "error"}, last},
		{[]string{"--tail", "2", "--logger", "train", "--level", "ERROR"}, long + last},
		{[]string{"--tail", "2", "--logger", "train", "--level", "ERROR", "-f"}, long + last},
		{[]string{"--tail", "2", "-f"}, last + "ordinary output\n"},
	} {
		args := append([]string{"logs", "-a", controller}, tc.args...)
		if got := runCLI(t, append(args, job.ID)...); got != tc.want {
			t.Errorf("args %v: got %d bytes, want %d", tc.args, len(got), len(tc.want))
		}
	}
	for _, flag := range []string{"--tail", "--offset"} {
		var out, stderr bytes.Buffer
		if Run([]string{"logs", "-a", controller, flag, "-1", job.ID}, &out, &stderr) == 0 || !strings.Contains(stderr.String(), "non-negative") {
			t.Errorf("expected %s validation, got %s", flag, stderr.String())
		}
	}
}
