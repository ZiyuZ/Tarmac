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
		return `{"tarmac_log":1,"time":"2026-05-01T00:00:00Z","level":"ERROR","logger":"` + logger + `","message":"` + message + `"}` + "\n"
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
	var attempts []model.JobAttempt
	if raw := runCLI(t, "logs", "-a", controller, "--list-attempts", job.ID); json.Unmarshal([]byte(raw), &attempts) != nil || len(attempts) != 1 || attempts[0].Attempt != 1 || attempts[0].Status != model.JobStatusSucceeded {
		t.Fatalf("history: %s", raw)
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, content},
		{[]string{"--attempt", "1"}, content},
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

func TestLogsAcrossAutomaticRetry(t *testing.T) {
	controller := startCLIEnv(t)
	dir := t.TempDir()
	cmd := `if mkdir first 2>/dev/null; then echo "ERROR 初次失败"; exit 7; fi; echo "second run"`
	out := runCLI(t, "run", "-a", controller, "--work-dir", dir, "--retries", "1", "--", cmd)
	var job model.Job
	if err := json.Unmarshal([]byte(out), &job); err != nil {
		t.Fatal(err)
	}
	var history []struct {
		model.JobAttempt
		Available bool `json:"log_available"`
	}
	for deadline := time.Now().Add(6 * time.Second); ; {
		raw := runCLI(t, "logs", "-a", controller, "--list-attempts", job.ID)
		if err := json.Unmarshal([]byte(raw), &history); err != nil {
			t.Fatal(err)
		}
		if len(history) == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected two executions: %s", raw)
		}
		time.Sleep(30 * time.Millisecond)
	}
	first := history[1]
	if first.Attempt != 1 || !first.Available || first.ExitCode == nil || *first.ExitCode != 7 || first.FailureReason != "exit 7" || history[0].Status != model.JobStatusSucceeded {
		t.Fatalf("unexpected history: %+v", history)
	}
	if got := runCLI(t, "logs", "-a", controller, "--attempt", "1", "--tail", "1", "--level", "ERROR", job.ID); got != "ERROR 初次失败\n" {
		t.Errorf("first: %q", got)
	}
	if got := runCLI(t, "logs", "-a", controller, job.ID); got != "second run\n" {
		t.Errorf("latest: %q", got)
	}
}
