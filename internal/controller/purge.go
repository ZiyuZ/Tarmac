package controller

import (
	"context"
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
	"github.com/ZiyuZ/Tarmac/internal/safefs"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func (c *Controller) handlePurge(w http.ResponseWriter, r *http.Request) {
	var req model.PurgeRequest
	if err := decodeRequest(r.Body, &req); err != nil || len(req.IDs) == 0 {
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
	var out model.PurgeResponse
	for _, id := range req.IDs {
		if r.Context().Err() != nil {
			return
		}
		out.Batches = append(out.Batches, c.purgeBatch(r.Context(), id, req.DryRun, false))
	}
	writeJSON(w, 200, out)
}

func (c *Controller) purgeBatch(ctx context.Context, id string, dry, automatic bool) model.PurgeResult {
	result := model.PurgeResult{ID: id, Status: "blocked"}
	if !dry {
		lock := c.purgeLock(id)
		lock.Lock()
		defer lock.Unlock()
	}
	b, err := c.store.PurgeCandidate(ctx, id)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	if automatic && !b.Archived {
		result.Error = "batch is not archived"
		return result
	}
	plan, err := c.purgePlan(ctx, id)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	if dry {
		result.Status = "preview"
		result.Bytes, err = c.cleanStorage(ctx, plan, true)
		if err != nil {
			result.Error = err.Error()
		}
		return result
	}
	if !b.PurgePending {
		c.settingsWriteMu.Lock()
		if automatic && !purgeDue(b, c.getSettings().AutoPurgeDays, model.NowUnix()) {
			c.settingsWriteMu.Unlock()
			result.Error = "retention period has not elapsed"
			return result
		}
		err = c.store.ClaimPurge(ctx, b, automatic)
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
	result.Bytes, err = c.cleanStorage(ctx, plan, false)
	if err == nil {
		err = c.store.FinishPurge(ctx, id)
	}
	if err != nil {
		result.Error = err.Error()
		if b.PurgeError != result.Error {
			if saveErr := c.store.RecordPurgeError(context.WithoutCancel(ctx), id, result.Error); saveErr == nil {
				b.PurgeError = result.Error
				c.events.Publish("batch_updated", b)
			}
		}
		return result
	}
	c.forgetStorageBatch(ctx, id)
	result.Status = "deleted"
	c.events.Publish("batch_deleted", map[string]string{"id": id})
	return result
}

type outputTarget struct {
	jobID string
	node  string
	req   model.WorkerPurgeRequest
}

type purgePlan struct {
	jobs    []*model.Job
	outputs []outputTarget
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
	type loc struct{ node, dir string }
	for _, j := range jobs {
		if !j.Status.IsTerminal() || !model.ValidPathComponent(j.ID) || !model.ValidPathComponent(j.Name) {
			return plan, fmt.Errorf("job %s is unfinished or has an unsafe path", j.ID)
		}
		attempts, err := c.store.ListJobAttempts(ctx, j.ID)
		if err != nil {
			return plan, err
		}
		seen := make(map[loc]bool)
		for _, a := range attempts {
			if a.OutputRemoved || a.AssignedNode == "" || a.OutputDir == "" {
				continue
			}
			k := loc{a.AssignedNode, a.OutputDir}
			if seen[k] {
				continue
			}
			seen[k] = true
			plan.outputs = append(plan.outputs, outputTarget{
				jobID: j.ID,
				node:  a.AssignedNode,
				req: model.WorkerPurgeRequest{
					BatchID:   id,
					JobName:   j.Name,
					OutputDir: a.OutputDir,
				},
			})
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
	req.DryRun = dry
	out, err := client.PurgeOutput(ctx, req)
	if err != nil || dry {
		return out.Bytes, err
	}
	if !out.Removed {
		return out.Bytes, errors.New("worker did not confirm output removal")
	}
	return out.Bytes, c.store.ConfirmOutputRemoval(ctx, target.jobID, target.node, req.OutputDir)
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
	for _, p := range paths {
		n, err := safefs.Process(ctx, root, p, dry)
		size += n
		if err != nil {
			return size, err
		}
	}
	if !dry && len(jobs) > 0 {
		return size, safefs.RemoveEmptyParent(root, filepath.Join("artifacts", jobs[0].BatchID, jobs[0].ID))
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
			c.purgeBatch(ctx, b.ID, false, true)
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

func parseAttemptLogDir(name string) (jobID string, attempt int, ok bool) {
	id, tail, found := strings.Cut(name, ".attempt-")
	if !found || id == "" {
		return "", 0, false
	}
	raw, suffix, found := strings.Cut(tail, "-")
	n, err := strconv.Atoi(raw)
	if !found || err != nil || n < 1 || suffix == "" {
		return "", 0, false
	}
	return id, n, true
}

func attemptLogs(root *os.Root) (map[string][]string, error) {
	info, err := safefs.Inspect(root, "logs")
	if err != nil || info == nil {
		return nil, err
	}
	entries, err := fs.ReadDir(root.FS(), "logs")
	if err != nil {
		return nil, err
	}
	paths := make(map[string][]string)
	for _, entry := range entries {
		if id, _, ok := parseAttemptLogDir(entry.Name()); ok {
			paths[id] = append(paths[id], filepath.Join("logs", entry.Name()))
		}
	}
	return paths, nil
}
