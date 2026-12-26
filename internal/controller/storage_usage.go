package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/safefs"
	"github.com/ZiyuZ/Tarmac/internal/store"
	"github.com/ZiyuZ/Tarmac/internal/syncer"
)

// scanGuard prevents concurrent storage scans on the same node and detects
// config invalidations during an active scan. Snapshots live in SQLite only.
type scanGuard struct {
	mu       sync.Mutex
	scanning map[string]uint64
	gen      map[string]uint64
}

func (g *scanGuard) begin(node string) (uint64, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.scanning == nil {
		g.scanning = make(map[string]uint64)
		g.gen = make(map[string]uint64)
	}
	if _, busy := g.scanning[node]; busy {
		return 0, false
	}
	gen := g.gen[node]
	g.scanning[node] = gen
	return gen, true
}

func (g *scanGuard) finish(node string, startGen uint64) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.scanning, node)
	return g.gen[node] == startGen
}

func (g *scanGuard) bump(node string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.gen == nil {
		g.gen = make(map[string]uint64)
	}
	g.gen[node]++
}

func (c *Controller) invalidateStorage(node string) {
	c.scans.bump(node)
	_ = c.store.DeleteStorageSnapshot(context.Background(), node)
}

func (c *Controller) markStorageStale(node string) {
	c.scans.bump(node)
	_ = c.store.MarkStorageSnapshotStale(context.Background(), node)
}

func (c *Controller) forgetStorageBatch(ctx context.Context, batchID string) {
	snaps, err := c.store.ListStorageSnapshots(ctx)
	if err != nil {
		return
	}
	for _, snap := range snaps {
		matched := false
		for _, job := range snap.Jobs {
			if job.BatchID == batchID {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		c.scans.bump(snap.Node)
		filtered := make([]model.StorageJob, 0, len(snap.Jobs))
		for _, job := range snap.Jobs {
			if job.BatchID != batchID {
				filtered = append(filtered, job)
			}
		}
		snap.Jobs = filtered
		snap.Stale = true
		_ = c.store.SaveStorageSnapshot(ctx, snap)
	}
}

func (c *Controller) handleStorageSnapshots(w http.ResponseWriter, r *http.Request) {
	all, err := c.store.ListStorageSnapshots(r.Context())
	if err != nil {
		writeErr(w, err)
		return
	}
	q := r.URL.Query()
	snapshots := make([]*model.StorageSnapshot, 0, len(all))
	for _, snap := range all {
		if q.Has("node") && q.Get("node") != snap.Node {
			continue
		}
		if job, batch := q.Get("job"), q.Get("batch"); job != "" || batch != "" {
			rows := []model.StorageJob{}
			for _, row := range snap.Jobs {
				if (job == "" || row.JobID == job) && (batch == "" || row.BatchID == batch) {
					rows = append(rows, row)
				}
			}
			if len(rows) == 0 {
				continue
			}
			snapshots = append(snapshots, &model.StorageSnapshot{
				Node: snap.Node, ScannedAt: snap.ScannedAt, Stale: snap.Stale,
				Jobs: rows, Resources: []model.StorageResource{},
			})
			continue
		}
		snapshots = append(snapshots, snap)
	}
	writeJSON(w, http.StatusOK, map[string]any{"snapshots": snapshots})
}

func (c *Controller) handleStorageScan(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Node     *string `json:"node"`
		External bool    `json:"external"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(&request) != nil || dec.Decode(new(any)) != io.EOF || request.Node == nil {
		writeJSONError(w, 400, "specify a node or an empty string for the controller")
		return
	}
	id := *request.Node
	gen, ok := c.scans.begin(id)
	if !ok {
		writeJSONError(w, http.StatusConflict, "another storage scan is already running")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
	defer cancel()
	result, err := c.scanStorage(ctx, id, request.External)
	if ctx.Err() != nil {
		result, err = nil, ctx.Err()
	}
	if !c.scans.finish(id, gen) {
		writeJSONError(w, http.StatusConflict, "storage configuration changed during scan")
		return
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	result.Stale = false
	_ = c.store.SaveStorageSnapshot(r.Context(), result)
	writeJSON(w, http.StatusOK, result)
}

func (c *Controller) scanStorage(ctx context.Context, id string, external bool) (*model.StorageSnapshot, error) {
	var node *model.Node
	if id != "" {
		var err error
		node, err = c.store.GetNode(ctx, id)
		if err != nil {
			return nil, err
		}
	}
	if external && (node == nil || node.Kind == model.NodeKindDirect) {
		return nil, fmt.Errorf("%w: external scans require a managed worker", model.ErrInvalidInput)
	}
	jobs, err := c.store.StorageJobs(ctx, id)
	if err != nil {
		return nil, err
	}
	result := &model.StorageSnapshot{Node: id, Jobs: make([]model.StorageJob, 0, len(jobs)), Resources: []model.StorageResource{}, ExternalScanned: external}
	projects := make(map[string]string)
	for _, j := range jobs {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		project, ok := projects[j.WorkDir]
		if !ok {
			project = syncer.ResolveProjectName(j.WorkDir)
			projects[j.WorkDir] = project
		}
		result.Jobs = append(result.Jobs, model.StorageJob{JobID: j.ID, BatchID: j.BatchID, Name: j.Name, Project: project, Status: j.Status, Archived: j.Archived})
	}
	if node == nil {
		err = c.scanControllerFiles(ctx, result)
	} else {
		err = c.scanNodeFiles(ctx, node, jobs, result)
	}
	if err != nil {
		return nil, err
	}
	result.ScannedAt = model.NowUnix()
	return result, nil
}

func (c *Controller) scanControllerFiles(ctx context.Context, result *model.StorageSnapshot) error {
	root, err := os.OpenRoot(c.cfg.DataDir)
	if err != nil {
		return err
	}
	defer root.Close()
	attempts, err := attemptLogs(root)
	if err != nil {
		return fmt.Errorf("list attempt logs: %w", err)
	}
	for i := range result.Jobs {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		row := &result.Jobs[i]
		if !model.ValidPathComponent(row.JobID) || !model.ValidPathComponent(row.BatchID) {
			row.Error = "invalid storage identity"
			continue
		}
		measure := func(p string) int64 {
			info, err := safefs.Inspect(root, p)
			var size int64
			if err == nil && info != nil {
				size, err = safefs.Size(ctx, root, p)
			}
			if err != nil && row.Error == "" {
				row.Error = err.Error()
			}
			return size
		}
		row.ArtifactsBytes = measure(filepath.Join("artifacts", row.BatchID, row.JobID))
		row.LogsBytes = measure(filepath.Join("logs", row.JobID+".log"))
		for _, p := range attempts[row.JobID] {
			row.LogsBytes += measure(p)
		}
		row.Bytes = row.ArtifactsBytes + row.LogsBytes
	}
	return nil
}

func (c *Controller) scanNodeFiles(ctx context.Context, node *model.Node, jobs []store.StorageJob, result *model.StorageSnapshot) error {
	client, ok := c.transport.Client(node.ID)
	if !ok {
		return errWorkerOffline
	}
	if c.transport.Draining(node.ID) {
		return errWorkerUpgrading
	}
	req := model.WorkerStorageRequest{ResourceRoot: node.ResourceRoot}
	var err error
	if result.ExternalScanned {
		req.External, err = c.store.ListExternalResources(ctx, node.ID, nil)
		if err != nil {
			return err
		}
	}
	for _, j := range jobs {
		for _, dir := range j.Outputs {
			req.Outputs = append(req.Outputs, model.StorageTarget{JobID: j.ID, BatchID: j.BatchID, JobName: j.Name, OutputDir: dir})
		}
	}
	report, err := client.ScanStorage(ctx, req)
	if err != nil {
		return err
	}
	for i := range result.Jobs {
		row := &result.Jobs[i]
		if measured, ok := report.Outputs[row.JobID]; ok {
			row.StorageSize = measured
		}
	}
	result.Resources = append(result.Resources, report.Resources...)
	result.Errors = report.Errors
	return nil
}
