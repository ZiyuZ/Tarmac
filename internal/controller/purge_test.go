package controller

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
	"github.com/ZiyuZ/Tarmac/internal/worker"
)

func purgeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func seedPurgeBatch(t *testing.T, st *store.Store, id string, jobs ...model.Job) {
	t.Helper()
	ctx := t.Context()
	if err := st.CreateBatch(ctx, &model.Batch{ID: id}); err != nil {
		t.Fatal(err)
	}
	for i, job := range jobs {
		if job.ID == "" {
			job.ID = fmt.Sprintf("%s-%d", id, i)
		}
		if job.Name == "" {
			job.Name = job.ID
		}
		job.BatchID = id
		if len(job.Command) == 0 {
			job.Command = []string{"true"}
		}
		if err := st.CreateJob(ctx, &job); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPurgeRestartWithPartialWorkerAcknowledgements(t *testing.T) {
	ctx := t.Context()
	data := t.TempDir()
	db := filepath.Join(data, "jobs.db")
	open := func() *store.Store {
		st, err := store.Open(db)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { st.Close() })
		return st
	}
	st := open()
	newController := func() *Controller {
		c := New(Config{DataDir: data}, st, nil, nil, nil)
		t.Cleanup(c.notify.Close)
		return c
	}
	connect := func(c *Controller, node, dir string) {
		srv, err := worker.NewServer(worker.Config{DataDir: dir, Token: "tok"})
		if err != nil {
			t.Fatal(err)
		}
		server := httptest.NewServer(srv.Handler())
		t.Cleanup(server.Close)
		_, err = c.transport.StartNode(ctx, &model.Node{ID: node, Kind: model.NodeKindDirect, Token: "tok", WorkerURL: server.URL, Enabled: true})
		if err != nil {
			t.Fatal(err)
		}
	}
	c := newController()
	first, second := t.TempDir(), t.TempDir()
	connect(c, "first", first)
	dir := "data/jobs/b/b-0"
	seedPurgeBatch(t, st, "b", model.Job{Status: model.JobStatusFailed, ExecutionID: "a1", AssignedNode: "first", OutputDir: dir, Attempt: 1})
	job, err := st.GetJob(ctx, "b-0")
	if err != nil {
		t.Fatal(err)
	}
	job.Attempt = 2
	job.AssignedNode = "second"
	job.ExecutionID = "a2"
	job.Status = model.JobStatusSucceeded
	if err := st.UpdateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertJobMetric(ctx, &model.JobMetric{JobID: job.ID, Metrics: map[string]float64{"loss": 1}}); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertNotificationLog(ctx, &model.NotificationLog{BatchID: "b", JobID: job.ID, EventType: "job_done", Status: "sent"}, model.NotifySmart); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ArchiveCompletedBatches(ctx, nil, nil); err != nil {
		t.Fatal(err)
	}
	paths := []string{
		filepath.Join(first, dir, "exit.json"),
		filepath.Join(second, dir, "exit.json"),
		filepath.Join(data, "logs/b-0.log"),
		filepath.Join(data, "logs/b-0.attempt-1-123/b-0.log"),
		filepath.Join(data, "artifacts/b/b-0/result.txt"),
	}
	for i, path := range paths {
		purgeFile(t, path, []string{`{"execution_id":"a1"}`, `{"execution_id":"a2"}`, "log", "old", "result"}[i])
	}
	other := filepath.Join(data, "logs/b-00.log")
	purgeFile(t, other, "untouched")

	preview := c.purgeBatch(ctx, "b", true, false)
	if preview.Status != "preview" || preview.Bytes <= 12 || !strings.Contains(preview.Error, "second") {
		t.Fatalf("preview %+v", preview)
	}
	if _, err := os.Stat(paths[0]); err != nil {
		t.Fatal(err)
	}
	pending := c.purgeBatch(ctx, "b", false, false)
	if pending.Status != "pending" || !strings.Contains(pending.Error, "offline") {
		t.Fatal(pending)
	}
	attempts, err := st.ListJobAttempts(ctx, job.ID)
	if err != nil || len(attempts) != 2 || !attempts[0].OutputRemoved || attempts[1].OutputRemoved {
		t.Fatalf("expected confirmed removal only for first worker: %+v, %v", attempts, err)
	}
	if _, err := os.Stat(paths[0]); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("first output was not removed", err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopen controller with second worker online and resume pending purge.
	st = open()
	c = newController()
	connect(c, "second", second)
	c.resumePurges(ctx)
	if _, err := st.GetBatch(ctx, "b"); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("pending purge not resumed: %v", err)
	}
	for _, path := range paths {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("retained %s: %v", path, err)
		}
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal(err)
	}
}
