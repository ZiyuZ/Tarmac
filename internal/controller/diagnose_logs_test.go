package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/ZiyuZ/Tarmac/internal/logpage"
	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/transport"
)

type diagnosticLogWorker struct {
	transport.WorkerClient
	calls int
}

func (worker *diagnosticLogWorker) Logs(ctx context.Context, execution string, q logpage.Query, limit int64) (*model.WorkerLogsResponse, error) {
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) > 3*time.Second || execution != "current" || q.Level != "ERROR" || limit != 8192 {
		return nil, errors.New("invalid live error request")
	}
	if worker.calls == 0 && (q.Tail == nil || *q.Tail != 5) || worker.calls > 0 && q.Tail != nil {
		return nil, errors.New("invalid tail position")
	}
	worker.calls++
	if worker.calls > 5 {
		return nil, errors.New("followed a growing log indefinitely")
	}
	line := fmt.Sprintf("ERROR line %d\n", worker.calls)
	return &model.WorkerLogsResponse{Data: line, NextOffset: q.Offset + int64(len(line))}, nil
}

func TestDiagnoseLiveErrors(t *testing.T) {
	c := &Controller{cfg: Config{DataDir: t.TempDir()}, transport: transport.NewManager(transport.ManagerConfig{})}
	job := &model.Job{ID: "train", AssignedNode: "node", ExecutionID: "current", Status: model.JobStatusRunning}
	if err := os.MkdirAll(filepath.Dir(c.logPath(job.ID)), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.logPath(job.ID), []byte("ERROR previous attempt\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if text, err := c.recentErrors(t.Context(), job); err == nil || text != "" {
		t.Fatalf("disconnected worker: %q, %v", text, err)
	}
	c.transport.RegisterDirect(&model.Node{ID: "node"}, &diagnosticLogWorker{})
	text, err := c.recentErrors(t.Context(), job)
	if err != nil || strings.Count(text, "ERROR") != 5 || !strings.HasSuffix(text, "line 5") {
		t.Fatalf("live: %q, %v", text, err)
	}
}

func TestDiagnoseRetryArchivesPreviousErrors(t *testing.T) {
	env := setupTestController(t)
	ctx := t.Context()
	job := &model.Job{
		ID: "training", Name: "training", BatchID: "batch", Attempt: 1, ExecutionID: "first-run", FailureReason: "first reason",
		Command: []string{"train"}, Status: model.JobStatusFailed, CleanWorkspace: true, WorkDir: t.TempDir(),
	}
	if err := env.store.CreateBatch(ctx, &model.Batch{ID: job.BatchID}); err != nil {
		t.Fatal(err)
	}
	if err := env.store.CreateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	logPath := env.ctrl.logPath(job.ID)
	if err := os.MkdirAll(filepath.Dir(logPath), 0755); err != nil {
		t.Fatal(err)
	}
	content := "ERROR older\nERROR " + strings.Repeat("中", 3000) + "\nERROR two\nERROR three\nERROR four\nERROR newest\n"
	if err := os.WriteFile(logPath, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	endpoint := env.baseURL + "/api/jobs/" + job.ID
	diagnose := func() string {
		t.Helper()
		code, body := doJSONReq(t, "GET", endpoint+"/diagnose", nil)
		var d diagnosis
		if code != 200 || json.Unmarshal(body, &d) != nil || d.LogError != "" {
			t.Fatalf("diagnose: %d %s", code, body)
		}
		return d.Errors
	}
	text := diagnose()
	if len(text) > 8192 || !utf8.ValidString(text) || strings.Contains(text, "\uFFFD") || !strings.HasSuffix(text, "ERROR newest") || strings.Contains(text, "older") {
		t.Fatalf("unexpected error tail: %d bytes", len(text))
	}

	if code, body := doJSONReq(t, "POST", endpoint+"/retry", nil); code != 200 {
		t.Fatalf("retry: %d %s", code, body)
	}
	checkFirst := func() {
		t.Helper()
		code, body := doJSONReq(t, "GET", endpoint+"/attempts", nil)
		var rows []attemptInfo
		if code != 200 || json.Unmarshal(body, &rows) != nil || len(rows) == 0 {
			t.Fatalf("list: %d %s", code, body)
		}
		first := rows[len(rows)-1]
		if first.Attempt != 1 || !first.LogAvailable || first.FailureReason != "first reason" {
			t.Fatalf("first attempt: %+v", first)
		}
		code, body = doJSONReq(t, "GET", endpoint+"/logs?attempt=1&level=ERROR&tail=1", nil)
		var page model.WorkerLogsResponse
		if code != 200 || json.Unmarshal(body, &page) != nil || page.Data != "ERROR newest\n" || !page.EOF || page.NextOffset != int64(len(content)) {
			t.Fatalf("read: %d %s", code, body)
		}
	}
	checkFirst()
	if got := diagnose(); got != "" {
		t.Fatal("queued retry exposed previous errors")
	}
	retry, err := env.store.GetJob(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	node := &model.Node{ID: "node", Kind: model.NodeKindLocal, DataDir: t.TempDir()}
	// A clean sync of a shared local source fails before starting a process.
	if _, err := env.ctrl.claimJob(ctx, retry, &placement{node: node}); err == nil {
		t.Fatal("expected pre-launch failure")
	}
	failed, err := env.store.GetJob(ctx, job.ID)
	if err != nil || failed.Status != model.JobStatusFailed || failed.Attempt != 2 {
		t.Fatalf("failed retry: %+v %v", failed, err)
	}
	if err := os.MkdirAll(failed.OutputDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(failed.OutputDir, "output.log"), []byte("ERROR from previous run\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := diagnose(); got != "" {
		t.Fatal("sync failure exposed previous attempt errors")
	}
	if code, body := doJSONReq(t, "GET", endpoint+"/logs?level=ERROR", nil); code != 200 || strings.Contains(string(body), "previous") {
		t.Fatalf("stale log: %d %s", code, body)
	}
	checkFirst()
	for q, want := range map[string]int{"0": 400, "-1": 400, "1&attempt=2": 400, "1&follow=1": 400, "3": 404, "x": 400} {
		if code, body := doJSONReq(t, "GET", endpoint+"/logs?attempt="+q, nil); code != want {
			t.Fatalf("attempt %s: %d %s", q, code, body)
		}
	}
	history, err := filepath.Glob(filepath.Join(filepath.Dir(logPath), "*.attempt-1-*", filepath.Base(logPath)))
	if err != nil || len(history) != 1 {
		t.Fatalf("history: %+v %v", history, err)
	}
	if data, err := os.ReadFile(history[0]); err != nil || string(data) != content {
		t.Fatalf("previous archive was not preserved: %v", err)
	}
}
