package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/purgefs"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func (c *Controller) handlePurge(w http.ResponseWriter, r *http.Request) {
	var req model.PurgeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.IDs) == 0 {
		writeJSONError(w, 400, "provide batch ids")
		return
	}
	seen := map[string]bool{}
	for _, id := range req.IDs {
		if id == "" || seen[id] {
			writeJSONError(w, 400, "expected unique non-empty batch ids")
			return
		}
		seen[id] = true
	}
	if !req.DryRun && len(req.Tokens) == 0 {
		writeJSONError(w, 400, "preview the batch first and include its tokens")
		return
	}
	mode := purgeArchived
	if req.Force {
		if req.DryRun || req.CancelledOnly || len(req.IDs) != 1 {
			writeJSONError(w, 400, "force requires confirmation of one archived batch")
			return
		}
		mode = purgeForced
	}
	if req.CancelledOnly {
		mode = purgeCancelled
	}
	var out model.PurgeResponse
	for _, id := range req.IDs {
		if r.Context().Err() != nil {
			return
		}
		out.Batches = append(out.Batches, c.purgeBatch(r.Context(), id, req.Tokens[id], req.DryRun, mode))
	}
	writeJSON(w, 200, out)
}

type purgeMode int

const (
	purgeArchived purgeMode = iota
	purgeCancelled
	purgeAutomatic
	purgeForced
)

// The archive token binds confirmation to the exact previewed batch, even
// if an ID has been restored, reused or archived again in the meantime.
func (c *Controller) purgeBatch(ctx context.Context, id, token string, dry bool, mode purgeMode) model.PurgeResult {
	result := model.PurgeResult{ID: id, Status: "blocked"}
	// Serialize replays with the final commit. A delayed replay must never
	// remove the files of a new batch which reused the deleted batch's name.
	c.purgeMu.Lock()
	defer c.purgeMu.Unlock()
	force := mode == purgeForced
	checkException := force || (dry && mode == purgeArchived)
	b, err := c.store.PurgeCandidate(ctx, id, false)
	var gaps store.PurgeHistoryError
	if errors.As(err, &gaps) {
		result.HistoryGaps = gaps
		result.Error = gaps.Error()
		if !checkException {
			return result
		}
		// A history exception never waives the lifecycle or dependency checks.
		b, err = c.store.PurgeCandidate(ctx, id, true)
	}
	if err != nil {
		result.Error = err.Error()
		return result
	}
	wantArchived := mode != purgeCancelled
	if b.Archived != wantArchived || b.ArchiveToken == "" || (!dry && b.ArchiveToken != token) {
		result.Error = "batch changed or preview has expired"
		return result
	}
	plan, err := c.purgePlan(ctx, id)
	if err != nil {
		if len(gaps) > 0 {
			err = errors.Join(gaps, err)
		}
		result.Error = err.Error()
		return result
	}
	// Only a separate, single-archive confirmation can accept incomplete
	// history. Check every known directory before offering or claiming it.
	if !b.PurgePending && (len(gaps) > 0 || plan.sharedLegacyOutput) {
		if len(gaps) == 0 {
			result.Error = "retries share an output directory without complete storage history"
		}
		if !checkException {
			return result
		}
		result.Bytes, err = c.cleanStorage(ctx, plan, true)
		if err != nil {
			result.Error = err.Error()
			return result
		}
		if dry {
			result.ForceToken = b.ArchiveToken
			return result
		}
		result.Error = ""
		result.HistoryGaps = nil
	} else if force {
		result.Error = "force is only available for incomplete archive history"
		return result
	}
	if dry {
		result.Status = "preview"
		result.Token = b.ArchiveToken
	} else {
		if !b.PurgePending {
			// Serialize policy changes with the claim only, never with worker I/O.
			c.settingsWriteMu.Lock()
			if mode == purgeAutomatic && !purgeDue(b, c.getSettings().AutoPurgeDays, model.NowUnix()) {
				c.settingsWriteMu.Unlock()
				result.Error = "retention period has not elapsed"
				return result
			}
			if mode == purgeAutomatic {
				err = c.store.ClaimAutomaticPurge(ctx, id, token)
			} else {
				err = c.store.ClaimPurge(ctx, id, token, force)
			}
			c.settingsWriteMu.Unlock()
			if err != nil {
				result.Error = err.Error()
				return result
			}
			b.PurgePending = true
			if !b.Archived {
				b.Archived = true
				b.ArchivedAt = model.NowUnix()
			}
			c.events.Publish("batch_updated", b)
		}
		result.Status = "pending"
	}
	result.Bytes, err = c.cleanStorage(ctx, plan, dry)
	if dry {
		if err != nil {
			result.Error = err.Error()
		}
		return result
	}
	if err == nil {
		err = c.store.FinishPurge(ctx, id, token)
	}
	if err != nil {
		result.Error = err.Error()
		if b.PurgeError != result.Error {
			if saveErr := c.store.RecordPurgeError(context.WithoutCancel(ctx), id, token, result.Error); saveErr != nil {
				log.Printf("cannot record purge failure for %s: %v", id, saveErr)
			} else {
				b.PurgeError = result.Error
				c.events.Publish("batch_updated", b)
			}
		}
		return result
	}
	c.storage.forgetBatch(id)
	result.Status = "deleted"
	c.events.Publish("batch_deleted", map[string]string{"id": id})
	return result
}

type outputTarget struct {
	needsBinding bool
	jobID        string
	node         string
	req          model.WorkerPurgeRequest
}

type purgePlan struct {
	sharedLegacyOutput bool
	jobs               []*model.Job
	outputs            []outputTarget
}

func (c *Controller) purgePlan(ctx context.Context, id string) (purgePlan, error) {
	var plan purgePlan
	if !model.ValidPathComponent(id) {
		return plan, errors.New("unsafe batch ID")
	}
	jobs, err := c.store.ListJobs(ctx, store.JobFilter{BatchID: id})
	if err != nil {
		return plan, err
	}
	if len(jobs) == 0 {
		return plan, errors.New("empty batch")
	}
	plan.jobs = jobs
	for _, j := range jobs {
		if !j.Status.IsTerminal() || !model.ValidPathComponent(j.ID) || !model.ValidPathComponent(j.Name) {
			return plan, fmt.Errorf("job %s is unfinished or has an unsafe path", j.ID)
		}
		attempts, err := c.store.ListJobAttempts(ctx, j.ID)
		if err != nil {
			return plan, err
		}
		if (j.ExecutionID != "" || j.Attempt > 0) && len(attempts) == 0 {
			return plan, fmt.Errorf("job %s has incomplete execution history", j.ID)
		}
		// Old retries can refer to the same directory before and after
		// storage IDs were introduced. Never merge different known stores.
		type location struct{ node, dir string }
		stores := map[location]string{}
		ambiguous := map[location]bool{}
		for _, a := range attempts {
			if a.OutputRemoved || a.StorageID == "" {
				continue
			}
			loc := location{a.AssignedNode, a.OutputDir}
			if prior := stores[loc]; prior != "" && prior != a.StorageID {
				ambiguous[loc] = true
			}
			stores[loc] = a.StorageID
		}
		type key struct {
			location
			storageID string
		}
		targets := map[key]int{}
		for _, a := range attempts {
			if a.OutputRemoved {
				continue
			}
			if a.AssignedNode == "" || a.ExecutionID == "" {
				return plan, fmt.Errorf("job %s has an unknown worker or execution", j.ID)
			}
			if a.OutputDir == "" {
				return plan, fmt.Errorf("job %s has an unknown output location on %s", j.ID, a.AssignedNode)
			}
			loc := location{a.AssignedNode, a.OutputDir}
			k := key{loc, a.StorageID}
			if a.StorageID == "" {
				if ambiguous[loc] {
					return plan, fmt.Errorf("job %s has conflicting output storage identities", j.ID)
				}
				k.storageID = stores[loc]
			}
			index, ok := targets[k]
			if !ok {
				index = len(plan.outputs)
				targets[k] = index
				plan.outputs = append(plan.outputs, outputTarget{
					jobID: j.ID, node: a.AssignedNode,
					req: model.WorkerPurgeRequest{
						StorageID: k.storageID, BatchID: id, JobName: j.Name, OutputDir: a.OutputDir,
					},
				})
			}
			target := &plan.outputs[index]
			target.needsBinding = target.needsBinding || a.StorageID == ""
			req := &target.req
			if target.needsBinding && len(req.ExecutionIDs) > 0 {
				plan.sharedLegacyOutput = true
			}
			req.ExecutionIDs = append(req.ExecutionIDs, a.ExecutionID)
		}
	}
	return plan, nil
}

func (c *Controller) cleanOutput(ctx context.Context, target outputTarget, dry bool) (int64, error) {
	client, ok := c.transport.Client(target.node)
	if !ok {
		return 0, errors.New("worker offline")
	}
	req := target.req
	// Without a recorded storage ID, first prove ownership using the execution
	// marker. Persist the identity before deleting that evidence.
	if dry || target.needsBinding {
		probe := req
		probe.DryRun = true
		if target.needsBinding {
			// Require an execution marker even if another attempt has a storage ID.
			probe.StorageID = ""
		}
		out, err := client.PurgeOutput(ctx, probe)
		if err != nil {
			return 0, err
		}
		if out.StorageID == "" || (req.StorageID != "" && req.StorageID != out.StorageID) {
			return 0, errors.New("worker did not verify storage")
		}
		if dry {
			return out.Bytes, nil
		}
		req.StorageID = out.StorageID
		if err := c.store.BindOutputStorage(ctx, target.jobID, target.node, req.OutputDir, req.StorageID); err != nil {
			return 0, err
		}
	}
	req.DryRun = false
	out, err := client.PurgeOutput(ctx, req)
	if err != nil {
		return 0, err
	}
	if !out.Removed || out.StorageID != req.StorageID {
		return 0, errors.New("worker did not confirm removal on the expected storage")
	}
	return out.Bytes, c.store.ConfirmOutputRemoval(ctx, target.jobID, target.node, req.OutputDir, req.StorageID)
}

func (c *Controller) cleanStorage(ctx context.Context, plan purgePlan, dry bool) (int64, error) {
	var size int64
	var failures []error
	unavailable := map[string]bool{}
	for _, target := range plan.outputs {
		if err := ctx.Err(); err != nil {
			return size, err
		}
		if unavailable[target.node] {
			continue
		}
		n, err := c.cleanOutput(ctx, target, dry)
		size += n
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", target.node, err))
			unavailable[target.node] = true
			if !dry {
				return size, errors.Join(failures...)
			}
		}
	}
	// Preserve collected artifacts and logs until every worker has confirmed.
	local, err := c.cleanControllerFiles(ctx, plan.jobs, dry)
	return size + local, errors.Join(append(failures, err)...)
}

func (c *Controller) cleanControllerFiles(ctx context.Context, jobs []*model.Job, dry bool) (int64, error) {
	root, err := os.OpenRoot(c.cfg.DataDir)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	attempts, err := attemptLogs(root)
	if err != nil {
		return 0, err
	}
	var paths []string
	for _, j := range jobs {
		paths = append(paths, filepath.Join("artifacts", j.BatchID, j.ID), filepath.Join("logs", j.ID+".log"))
		paths = append(paths, attempts[j.ID]...)
	}
	var size int64
	for _, path := range paths {
		n, err := purgefs.Process(ctx, root, path, dry)
		size += n
		if err != nil {
			return size, err
		}
	}
	if !dry && len(jobs) > 0 {
		return size, purgefs.RemoveEmptyParent(root, filepath.Join("artifacts", jobs[0].BatchID, jobs[0].ID))
	}
	return size, nil
}

func purgeDue(b *model.Batch, days int, now int64) bool {
	if !b.Archived {
		return false
	}
	if b.PurgePending {
		return true
	}
	if b.TTLSec > 0 {
		return b.ExpiresAt > 0 && b.ExpiresAt <= now
	}
	return days > 0 && b.ArchivedAt > 0 && b.ArchivedAt <= now-int64(days)*86400
}

func (c *Controller) resumePurges(ctx context.Context) {
	archived := true
	batches, err := c.store.ListBatches(ctx, &archived)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("list archived batches: %v", err)
		}
		return
	}
	days := c.getSettings().AutoPurgeDays
	for _, b := range batches {
		if ctx.Err() != nil {
			return
		}
		if purgeDue(b, days, model.NowUnix()) {
			c.purgeBatch(ctx, b.ID, b.ArchiveToken, false, purgeAutomatic)
		}
	}
}

func (c *Controller) startPurgeLoop(ctx context.Context) func() {
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Go(func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			c.resumePurges(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
	return func() { cancel(); wg.Wait() }
}

// Index prior attempts once per scan or cleanup. The same job can own a
// current log and any number of archived attempt directories.
func attemptLogs(root *os.Root) (map[string][]string, error) {
	info, err := purgefs.Inspect(root, "logs")
	if err != nil || info == nil {
		return nil, err
	}
	entries, err := fs.ReadDir(root.FS(), "logs")
	if err != nil {
		return nil, err
	}
	paths := make(map[string][]string)
	for _, entry := range entries {
		id, tail, ok := strings.Cut(entry.Name(), ".attempt-")
		if !ok {
			continue
		}
		attempt, suffix, ok := strings.Cut(tail, "-")
		if n, err := strconv.Atoi(attempt); err != nil || n < 1 || !ok || suffix == "" {
			continue
		}
		paths[id] = append(paths[id], filepath.Join("logs", entry.Name()))
	}
	return paths, nil
}
