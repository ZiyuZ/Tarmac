package controller

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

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
	seedArchiveBatch(t, st, "b", model.Job{Status: model.JobStatusFailed, ExecutionID: "a1", AssignedNode: "first", OutputDir: dir, Attempt: 1})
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
	if err := st.InsertNotificationLog(ctx, &model.NotificationLog{BatchID: "b", JobID: job.ID, EventType: "job_done", Status: "sent"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ArchiveCompletedBatches(ctx, nil, nil); err != nil {
		t.Fatal(err)
	}
	paths := []string{filepath.Join(first, dir, "exit.json"), filepath.Join(second, dir, "exit.json"), filepath.Join(data, "logs/b-0.log"), filepath.Join(data, "logs/b-0.attempt-1-123/b-0.log"), filepath.Join(data, "artifacts/b/b-0/result.txt")}
	for i, path := range paths {
		purgeFile(t, path, []string{`{"execution_id":"a1"}`, `{"execution_id":"a2"}`, "log", "old", "result"}[i])
	}
	other := filepath.Join(data, "logs/b-00.log")
	purgeFile(t, other, "untouched")
	preview := c.purgeBatch(ctx, "b", "", true, purgeManual)
	if preview.Status != "preview" || preview.Bytes <= 12 || !strings.Contains(preview.Error, "second") || preview.Token == "" {
		t.Fatalf("preview %+v", preview)
	}
	if _, err := os.Stat(paths[0]); err != nil {
		t.Fatal(err)
	}
	pending := c.purgeBatch(ctx, "b", preview.Token, false, purgeManual)
	if pending.Status != "pending" || !strings.Contains(pending.Error, "offline") {
		t.Fatal(pending)
	}
	attempts, err := st.ListJobAttempts(ctx, job.ID)
	if err != nil || len(attempts) != 2 || attempts[0].StorageID == "" || !attempts[0].OutputRemoved || attempts[1].OutputRemoved {
		t.Fatalf("expected a verified receipt only for the first storage: %+v, %v", attempts, err)
	}
	if _, err := os.Stat(paths[0]); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("first output was not removed", err)
	}
	for _, path := range paths[1:] {
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.FinishPurge(ctx, "b", preview.Token); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("unconfirmed worker allowed commit: %v", err)
	}
	if _, err := st.RestoreBatch(ctx, "b"); !errors.Is(err, model.ErrConflict) {
		t.Fatal("restored pending batch", err)
	}
	if _, _, err := st.RetryJob(ctx, job.ID); !errors.Is(err, model.ErrConflict) {
		t.Fatal("retried pending job", err)
	}
	if _, err := st.SubmitJobs(ctx, &model.Batch{ID: "b"}, []store.JobSubmission{{Job: &model.Job{ID: "extra", BatchID: "b", Name: "new", Command: []string{"true"}}}}); !errors.Is(err, model.ErrConflict) {
		t.Fatal("appended pending batch", err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st = open()
	b, err := st.GetBatch(ctx, "b")
	if err != nil || !b.PurgePending || b.PurgeError == "" {
		t.Fatalf("lost pending state %+v %v", b, err)
	}
	if logs, err := st.ListNotificationLogs(ctx, store.NotificationFilter{}); err != nil || len(logs) != 1 {
		t.Fatalf("lost notification receipts: %v, %v", logs, err)
	}
	c = newController()
	// The already confirmed worker is now offline. A failed local cleanup
	// must still preserve the batch and allow retry without either worker.
	connect(c, "second", second)
	if err := os.Rename(filepath.Join(data, "logs"), filepath.Join(data, "saved")); err != nil {
		t.Fatal(err)
	}
	purgeFile(t, filepath.Join(data, "logs"), "not a directory")
	c.resumePurges(ctx)
	if _, err := st.GetJob(ctx, job.ID); err != nil {
		t.Fatal("forgot job during local failure", err)
	}
	if err := os.Remove(filepath.Join(data, "logs")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(data, "saved"), filepath.Join(data, "logs")); err != nil {
		t.Fatal(err)
	}
	c = newController()
	c.resumePurges(ctx)
	if _, err := st.GetBatch(ctx, "b"); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("pending purge not resumed: %v", err)
	}
	for _, path := range paths {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("retained %s: %v", path, err)
		}
	}
	if _, err := os.Stat(filepath.Join(data, "artifacts", "b")); !os.IsNotExist(err) {
		t.Fatal("retained empty controller batch directory", err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal(err)
	}
	if logs, err := st.ListNotificationLogs(ctx, store.NotificationFilter{}); err != nil || len(logs) != 0 {
		t.Fatal(logs, err)
	}
	if metrics, err := st.ListJobMetrics(ctx, job.ID, 0); err != nil || len(metrics) != 0 {
		t.Fatal(metrics, err)
	}
	if attempts, err := st.ListJobAttempts(ctx, job.ID); err != nil || len(attempts) != 0 {
		t.Fatal(attempts, err)
	}
}

func TestPurgeRequiresCurrentArchivePreview(t *testing.T) {
	env := setupTestController(t)
	ctx := t.Context()
	seedArchiveBatch(t, env.store, "b", model.Job{Status: model.JobStatusQueued})
	url := env.baseURL + "/api/batches/purge"
	preview := func() model.PurgeResult {
		code, data := doJSONReq(t, "POST", url, model.PurgeRequest{IDs: []string{"b"}, DryRun: true})
		var out model.PurgeResponse
		if code != 200 || json.Unmarshal(data, &out) != nil || len(out.Batches) != 1 {
			t.Fatal(code, string(data))
		}
		return out.Batches[0]
	}
	if row := preview(); row.Status != "blocked" || row.Token != "" {
		t.Fatal(row)
	}
	job, err := env.store.GetJob(ctx, "b-0")
	if err != nil {
		t.Fatal(err)
	}
	job.Status = model.JobStatusSucceeded
	if err := env.store.UpdateJob(ctx, job); err != nil {
		t.Fatal(err)
	}
	if _, err := env.store.ArchiveCompletedBatches(ctx, nil, nil); err != nil {
		t.Fatal(err)
	}
	row := preview()
	if row.Status != "preview" || row.Token == "" {
		t.Fatal(row)
	}
	if _, err := env.store.RestoreBatch(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	if _, err := env.store.ArchiveCompletedBatches(ctx, nil, nil); err != nil {
		t.Fatal(err)
	}
	if code, _ := doJSONReq(t, "POST", url, model.PurgeRequest{IDs: []string{"b"}}); code != 400 {
		t.Fatal(code)
	}
	result := env.ctrl.purgeBatch(ctx, "b", row.Token, false, purgeManual)
	if result.Status != "blocked" {
		t.Fatal(result)
	}
	if b, err := env.store.GetBatch(ctx, "b"); err != nil || b.PurgePending || !b.Archived {
		t.Fatal(b, err)
	}
}

func TestAutoPurgeUsesCurrentArchiveAge(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		dir := t.TempDir()
		st, err := store.Open(filepath.Join(dir, "test.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		seedArchiveBatch(t, st, "old", model.Job{Status: model.JobStatusSucceeded})
		seedArchiveBatch(t, st, "restored", model.Job{Status: model.JobStatusFailed})
		if _, err := st.ArchiveCompletedBatches(ctx, nil, nil); err != nil {
			t.Fatal(err)
		}
		c := New(Config{DataDir: dir}, st, nil, nil, nil)
		defer c.notify.Close()
		time.Sleep(7*24*time.Hour - time.Second)
		if _, err := st.RestoreBatch(ctx, "restored"); err != nil {
			t.Fatal(err)
		}
		if _, err := st.ArchiveCompletedBatches(ctx, nil, nil); err != nil {
			t.Fatal(err)
		}
		c.settings.AutoPurgeDays = 7
		c.resumePurges(ctx)
		time.Sleep(time.Second)
		c.settings.AutoPurgeDays = 0
		c.resumePurges(ctx)
		if _, err := st.GetBatch(ctx, "old"); err != nil {
			t.Fatal(err)
		}
		c.settings.AutoPurgeDays = 7
		c.resumePurges(ctx)
		if _, err := st.GetBatch(ctx, "old"); !errors.Is(err, model.ErrNotFound) {
			t.Fatal(err)
		}
		if _, err := st.GetBatch(ctx, "restored"); err != nil {
			t.Fatal(err)
		}
	})
}

func TestPurgeRejectsReusedNode(t *testing.T) {
	ctx := t.Context()
	base := t.TempDir()
	db, err := store.Open(filepath.Join(base, "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c := New(Config{DataDir: base}, db, nil, nil, nil)
	defer c.notify.Close()
	defer c.transport.DetachAll()
	mount := func(dir string) string {
		t.Helper()
		c.transport.StopNode("N", true)
		w, err := worker.NewServer(worker.Config{DataDir: dir, Token: "temporary"})
		if err != nil {
			t.Fatal(err)
		}
		srv := httptest.NewServer(w.Handler())
		t.Cleanup(srv.Close)
		n := &model.Node{ID: "N", Kind: model.NodeKindDirect, WorkerURL: srv.URL, DataDir: "data", Token: "temporary", Enabled: true}
		if _, err := c.transport.StartNode(ctx, n); err != nil {
			t.Fatal(err)
		}
		client, _ := c.transport.Client(n.ID)
		status, err := client.Status(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return status.StorageID
	}
	original := t.TempDir()
	id := mount(original)
	dir := "data/jobs/b/b-0"
	seedArchiveBatch(t, db, "b", model.Job{Status: model.JobStatusSucceeded, ExecutionID: "first", AssignedNode: "N", OutputDir: dir, StorageID: id, Attempt: 1})
	purgeFile(t, filepath.Join(original, dir, "exit.json"), `{"execution_id":"first"}`)
	file := filepath.Join(original, dir, "result")
	purgeFile(t, file, "weight")
	if _, err := db.ArchiveCompletedBatches(ctx, nil, nil); err != nil {
		t.Fatal(err)
	}
	preview := c.purgeBatch(ctx, "b", "", true, purgeManual)
	if preview.Status != "preview" || preview.Error != "" || preview.Bytes == 0 {
		t.Fatal(preview)
	}
	replacement := t.TempDir()
	mount(replacement)
	if out := c.purgeBatch(ctx, "b", preview.Token, false, purgeManual); out.Status != "pending" || !strings.Contains(out.Error, "storage changed") {
		t.Fatal(out)
	}
	if _, err := db.GetBatch(ctx, "b"); err != nil {
		t.Fatal("lost database record", err)
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal("lost original output", err)
	}
	if err := os.MkdirAll(filepath.Join(replacement, dir), 0755); err != nil {
		t.Fatal(err)
	}
	c.resumePurges(ctx)
	if _, err := os.Stat(filepath.Join(replacement, dir)); err != nil {
		t.Fatal("touched replacement directory", err)
	}
	mount(original)
	c.resumePurges(ctx)
	if _, err := db.GetBatch(ctx, "b"); !errors.Is(err, model.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Dir(filepath.Join(original, dir))); !os.IsNotExist(err) {
		t.Fatal("original batch directory survived purge", err)
	}
}

func TestPurgeActiveFinishedBatchRequiresUnchangedGeneration(t *testing.T) {
	env := setupTestController(t)
	ctx := t.Context()
	cancelled := model.Job{Status: model.JobStatusCancelled}
	seedArchiveBatch(t, env.store, "all", cancelled, cancelled)
	seedArchiveBatch(t, env.store, "mixed", cancelled, model.Job{Status: model.JobStatusSucceeded})
	seedArchiveBatch(t, env.store, "active", cancelled, model.Job{Status: model.JobStatusQueued})
	purge := func(id, token string) model.PurgeResult {
		t.Helper()
		req := model.PurgeRequest{IDs: []string{id}, DryRun: token == "", Tokens: map[string]string{id: token}}
		code, data := doJSONReq(t, "POST", env.baseURL+"/api/batches/purge", req)
		var out model.PurgeResponse
		if code != 200 || json.Unmarshal(data, &out) != nil || len(out.Batches) != 1 {
			t.Fatal(code, string(data))
		}
		return out.Batches[0]
	}
	if r := purge("active", ""); r.Status != "blocked" {
		t.Fatal(r)
	}
	// A finished active batch with succeeded + cancelled jobs can be purged directly.
	mixedPreview := purge("mixed", "")
	if mixedPreview.Status != "preview" || mixedPreview.Token == "" {
		t.Fatal(mixedPreview)
	}
	if r := purge("mixed", mixedPreview.Token); r.Status != "deleted" {
		t.Fatal(r)
	}
	if _, err := env.store.GetBatch(ctx, "mixed"); !errors.Is(err, model.ErrNotFound) {
		t.Fatal(err)
	}

	log := env.ctrl.logPath("all-0")
	purgeFile(t, log, "test")
	first := purge("all", "")
	if first.Status != "preview" || first.Token == "" || first.Bytes != 4 {
		t.Fatal(first)
	}
	if b, err := env.store.GetBatch(ctx, "all"); err != nil || b.Archived || b.PurgePending {
		t.Fatal(b, err)
	}
	retry, _, err := env.store.RetryJob(ctx, "all-0")
	if err != nil {
		t.Fatal(err)
	}
	if r := purge("all", first.Token); r.Status != "blocked" {
		t.Fatal(r)
	}
	retry.Status = model.JobStatusCancelled
	if err := env.store.UpdateJob(ctx, retry); err != nil {
		t.Fatal(err)
	}
	if r := purge("all", first.Token); r.Status != "blocked" {
		t.Fatal(r)
	}
	next := purge("all", "")
	if next.Status != "preview" || next.Token == first.Token || next.Bytes != 4 {
		t.Fatal(next)
	}
	if r := purge("all", next.Token); r.Status != "deleted" {
		t.Fatal(r)
	}
	if _, err := os.Stat(log); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("log retained", err)
	}
	if _, err := env.store.GetBatch(ctx, "all"); !errors.Is(err, model.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestPurgePreviewIdentifiesIncompleteHistory(t *testing.T) {
	env := setupTestController(t)
	ctx := t.Context()
	if err := env.store.CreateBatch(ctx, &model.Batch{ID: "old", Archived: true}); err != nil {
		t.Fatal(err)
	}
	for id, attempts := range map[string]int{"train": 3, "eval": 2, "complete": 1, "blocked": 0} {
		j := &model.Job{ID: id, Name: id, BatchID: "old", Command: []string{"train"}, Status: model.JobStatusFailed, Attempt: attempts, ExecutionID: id + "-last"}
		if attempts == 0 {
			j.Status = model.JobStatusBlocked
			j.ExecutionID = ""
		}
		if err := env.store.CreateJob(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	code, body := doJSONReq(t, "POST", env.baseURL+"/api/batches/purge", model.PurgeRequest{IDs: []string{"old"}, DryRun: true})
	var out model.PurgeResponse
	if code != 200 || json.Unmarshal(body, &out) != nil || len(out.Batches) != 1 {
		t.Fatalf("%d %s", code, body)
	}
	r := out.Batches[0]
	if r.Status != "blocked" || r.Token != "" || len(r.HistoryGaps) != 2 || r.HistoryGaps[0].Name != "eval" || r.HistoryGaps[0].Recorded != 1 || r.HistoryGaps[0].Attempts != 2 ||
		r.HistoryGaps[1].JobID != "train" || !strings.Contains(r.Error, "1/3") {
		t.Fatalf("%s", body)
	}
	b, err := env.store.GetBatch(ctx, "old")
	if err != nil || b.PurgePending || !errors.Is(env.store.ClaimPurge(ctx, "old", b.ArchiveToken, false), model.ErrConflict) {
		t.Fatal(b, err)
	}
}

func TestForcePurgeLegacyHistory(t *testing.T) {
	env := setupTestController(t)
	registerAndStartLocalNode(t, env)
	ctx := t.Context()
	client, ok := env.ctrl.transport.Client("local")
	if !ok {
		t.Fatal("worker offline")
	}
	status, err := client.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	url := env.baseURL + "/api/batches/purge"
	for _, req := range []model.PurgeRequest{
		{Force: true, IDs: []string{"a", "b"}},
		{Force: true, IDs: []string{"a"}, DryRun: true},
	} {
		if code, _ := doJSONReq(t, "POST", url, req); code != 400 {
			t.Fatal(code)
		}
	}
	for _, tc := range []struct {
		id         string
		gap        bool
		knownStore string
	}{
		{"missing", true, ""},
		{"shared", false, ""},
		{"mixed", false, status.StorageID},
	} {
		t.Run(tc.id, func(t *testing.T) {
			id := tc.id
			dir := filepath.Join(env.workerDir, "jobs", id, id+"-0")
			job := model.Job{Status: model.JobStatusFailed, AssignedNode: "local", Attempt: 1, ExecutionID: "first", OutputDir: dir}
			if tc.gap {
				job.Attempt = 3
				job.ExecutionID = "last"
			}
			seedArchiveBatch(t, env.store, id, job)
			if !tc.gap {
				j, err := env.store.GetJob(ctx, id+"-0")
				if err != nil {
					t.Fatal(err)
				}
				j.Attempt, j.ExecutionID, j.StorageID = 2, "last", tc.knownStore
				if err := env.store.UpdateJob(ctx, j); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := env.store.ArchiveCompletedBatches(ctx, nil, nil); err != nil {
				t.Fatal(err)
			}
			marker := filepath.Join(dir, ".tarmac-execution")
			log := env.ctrl.logPath(id + "-0")
			purgeFile(t, log, "hello")
			purgeFile(t, marker, "last")
			request := func(token string, force bool) model.PurgeResult {
				t.Helper()
				req := model.PurgeRequest{IDs: []string{id}, DryRun: token == "", Tokens: map[string]string{id: token}, Force: force}
				code, data := doJSONReq(t, "POST", url, req)
				var out model.PurgeResponse
				if code != 200 || json.Unmarshal(data, &out) != nil || len(out.Batches) != 1 {
					t.Fatal(code, string(data))
				}
				return out.Batches[0]
			}
			r := request("", false)
			if r.Status != "blocked" || r.Token != "" || r.ForceToken == "" || r.Bytes != 9 || (len(r.HistoryGaps) > 0) != tc.gap {
				t.Fatalf("preview %+v", r)
			}
			if r := request(r.ForceToken, false); r.Status != "blocked" {
				t.Fatal(r)
			}
			if r := request("stale", true); r.Status != "blocked" {
				t.Fatal(r)
			}
			if r := env.ctrl.purgeBatch(ctx, id, r.ForceToken, false, purgeAutomatic); r.Status != "blocked" {
				t.Fatal(r)
			}
			purgeFile(t, marker, "not-this-job")
			if r := request("", false); r.ForceToken != "" || r.Status != "blocked" {
				t.Fatal(r)
			}
			if r := request(r.ForceToken, true); r.Status != "blocked" {
				t.Fatal(r)
			}
			if b, err := env.store.GetBatch(ctx, id); err != nil || b.PurgePending {
				t.Fatal(b, err)
			}
			if _, err := os.Stat(log); err != nil {
				t.Fatal(err)
			}
			purgeFile(t, marker, "last")
			if r := request(r.ForceToken, true); r.Status != "deleted" || r.Bytes != 9 {
				t.Fatal(r)
			}
			for _, path := range []string{dir, log} {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatal(path, err)
				}
			}
			if _, err := env.store.GetBatch(ctx, id); !errors.Is(err, model.ErrNotFound) {
				t.Fatal(err)
			}
		})
	}
}
