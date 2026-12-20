package controller

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func TestCancelBatchAndArchive(t *testing.T) {
	env := setupTestController(t)
	ctx := t.Context()

	// Seed a batch with 1 succeeded job and 2 queued jobs (no node registered, so they stay queued).
	seedArchiveBatch(t, env.store, "mix",
		model.Job{Status: model.JobStatusSucceeded},
		model.Job{Status: model.JobStatusQueued},
		model.Job{Status: model.JobStatusQueued},
	)

	// Cancel remaining + archive in one call.
	code, raw := doJSONReq(t, http.MethodPost, env.baseURL+"/api/batches/mix/cancel", map[string]any{
		"source":  "web",
		"archive": true,
	})
	if code != http.StatusOK {
		t.Fatalf("cancel batch: %d %s", code, raw)
	}
	var resp model.CancelBatchResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		t.Fatal(err)
	}
	if resp.BatchID != "mix" || resp.Cancelled != 2 || resp.Cancelling != 0 || !resp.Archived || len(resp.Errors) != 0 {
		t.Fatalf("unexpected cancel batch response: %+v", resp)
	}
	b, err := env.store.GetBatch(ctx, "mix")
	if err != nil || !b.Archived {
		t.Fatalf("expected batch archived: %+v %v", b, err)
	}
	jobs, err := env.store.ListJobs(ctx, store.JobFilter{BatchID: "mix"})
	if err != nil {
		t.Fatal(err)
	}
	counts := map[model.JobStatus]int{}
	for _, j := range jobs {
		counts[j.Status]++
	}
	if counts[model.JobStatusSucceeded] != 1 || counts[model.JobStatusCancelled] != 2 {
		t.Fatalf("unexpected statuses after cancel: %+v", counts)
	}
}

func TestCancelBatchWithoutArchiveAllowsDirectPurge(t *testing.T) {
	env := setupTestController(t)
	ctx := t.Context()

	seedArchiveBatch(t, env.store, "drop",
		model.Job{Status: model.JobStatusSucceeded},
		model.Job{Status: model.JobStatusQueued},
	)

	// Cannot purge while a job is still queued.
	code, raw := doJSONReq(t, http.MethodPost, env.baseURL+"/api/batches/purge", model.PurgeRequest{IDs: []string{"drop"}, DryRun: true})
	var preview model.PurgeResponse
	if code != http.StatusOK || json.Unmarshal(raw, &preview) != nil || preview.Batches[0].Status != "blocked" {
		t.Fatalf("expected blocked preview: %d %s", code, raw)
	}

	// Cancel remaining without archiving.
	code, raw = doJSONReq(t, http.MethodPost, env.baseURL+"/api/batches/drop/cancel", map[string]any{"source": "web"})
	if code != http.StatusOK {
		t.Fatalf("cancel batch: %d %s", code, raw)
	}
	b, err := env.store.GetBatch(ctx, "drop")
	if err != nil || b.Archived {
		t.Fatalf("batch should remain active: %+v %v", b, err)
	}

	// Now preview & purge directly without archiving!
	code, raw = doJSONReq(t, http.MethodPost, env.baseURL+"/api/batches/purge", model.PurgeRequest{IDs: []string{"drop"}, DryRun: true})
	if code != http.StatusOK || json.Unmarshal(raw, &preview) != nil || preview.Batches[0].Status != "preview" {
		t.Fatalf("expected preview after cancel: %d %s", code, raw)
	}
	code, raw = doJSONReq(t, http.MethodPost, env.baseURL+"/api/batches/purge", model.PurgeRequest{
		IDs:    []string{"drop"},
		Tokens: map[string]string{"drop": preview.Batches[0].Token},
	})
	var purged model.PurgeResponse
	if code != http.StatusOK || json.Unmarshal(raw, &purged) != nil || purged.Batches[0].Status != "deleted" {
		t.Fatalf("expected direct delete: %d %s", code, raw)
	}
}
