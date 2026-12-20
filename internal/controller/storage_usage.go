package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/purgefs"
	"github.com/ZiyuZ/Tarmac/internal/store"
	"github.com/ZiyuZ/Tarmac/internal/syncer"
)

// Retain only the last completed scan per location, persisted in SQLite so
// snapshots survive restarts. Readers can keep using the cached snapshot while
// a refresh runs, even if that refresh is cancelled or fails.
type storageCache struct {
	mu      sync.Mutex
	store   *store.Store
	entries map[string]*storageEntry
}

type storageEntry struct {
	snapshot *model.StorageSnapshot
	scanning bool
	gen      uint64
}

type storageScanToken struct {
	entry *storageEntry
	gen   uint64
}

func (s *storageCache) attachStore(st *store.Store) {
	if st == nil {
		return
	}
	snaps, err := st.ListStorageSnapshots(context.Background())
	s.mu.Lock()
	defer s.mu.Unlock()
	s.store = st
	if err != nil {
		return
	}
	if s.entries == nil {
		s.entries = make(map[string]*storageEntry, len(snaps))
	}
	for _, snap := range snaps {
		if _, exists := s.entries[snap.Node]; !exists {
			s.entries[snap.Node] = &storageEntry{snapshot: snap}
		}
	}
}

func (s *storageCache) invalidate(node string) {
	s.mu.Lock()
	delete(s.entries, node)
	st := s.store
	s.mu.Unlock()
	if st != nil {
		_ = st.DeleteStorageSnapshot(context.Background(), node)
	}
}

func (s *storageCache) markStale(node string) {
	s.mu.Lock()
	entry := s.entries[node]
	if entry != nil {
		entry.gen++
		if entry.snapshot != nil && !entry.snapshot.Stale {
			cp := *entry.snapshot
			cp.Stale = true
			entry.snapshot = &cp
		}
	}
	st := s.store
	s.mu.Unlock()
	if st != nil {
		_ = st.MarkStorageSnapshotStale(context.Background(), node)
	}
}

func (s *storageCache) begin(node string) *storageScanToken {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.entries == nil {
		s.entries = make(map[string]*storageEntry)
	}
	entry := s.entries[node]
	if entry == nil {
		entry = &storageEntry{}
		s.entries[node] = entry
	}
	if entry.scanning {
		return nil
	}
	entry.scanning = true
	return &storageScanToken{entry: entry, gen: entry.gen}
}

func (s *storageCache) finish(node string, token *storageScanToken, snapshot *model.StorageSnapshot) bool {
	s.mu.Lock()
	entry := s.entries[node]
	if token == nil || entry != token.entry || entry.gen != token.gen {
		if token != nil && entry == token.entry {
			entry.scanning = false
		}
		s.mu.Unlock()
		return false
	}
	entry.scanning = false
	var toPersist *model.StorageSnapshot
	if snapshot != nil {
		snapshot.Stale = false
		entry.snapshot = snapshot
		toPersist = snapshot
	} else if entry.snapshot == nil {
		delete(s.entries, node)
	}
	st := s.store
	s.mu.Unlock()
	if st != nil && toPersist != nil {
		_ = st.SaveStorageSnapshot(context.Background(), toPersist)
	}
	return true
}

// Remove jobs belonging to a purged batch from cached snapshots and mark those
// snapshots stale without discarding unaffected job and resource measurements.
func (s *storageCache) forgetBatch(id string) {
	s.mu.Lock()
	var updated []*model.StorageSnapshot
	for _, entry := range s.entries {
		if entry.scanning {
			entry.gen++
		}
		if entry.snapshot == nil {
			continue
		}
		matched := false
		for _, job := range entry.snapshot.Jobs {
			if job.BatchID == id {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		filtered := make([]model.StorageJob, 0, len(entry.snapshot.Jobs))
		for _, job := range entry.snapshot.Jobs {
			if job.BatchID != id {
				filtered = append(filtered, job)
			}
		}
		cp := *entry.snapshot
		cp.Jobs = filtered
		cp.Stale = true
		entry.snapshot = &cp
		updated = append(updated, &cp)
	}
	st := s.store
	s.mu.Unlock()
	if st != nil {
		for _, snap := range updated {
			_ = st.SaveStorageSnapshot(context.Background(), snap)
		}
	}
}

func (c *Controller) handleStorageSnapshots(w http.ResponseWriter, r *http.Request) {
	snapshots := []*model.StorageSnapshot{}
	q := r.URL.Query()
	c.storage.mu.Lock()
	for node, entry := range c.storage.entries {
		if entry.snapshot != nil && (!q.Has("node") || q.Get("node") == node) {
			snapshots = append(snapshots, entry.snapshot)
		}
	}
	c.storage.mu.Unlock()
	// Job and batch details need only the matching rows, never a rescan.
	if job, batch := q.Get("job"), q.Get("batch"); job != "" || batch != "" {
		matches := []*model.StorageSnapshot{}
		for _, source := range snapshots {
			rows := []model.StorageJob{}
			for _, row := range source.Jobs {
				if (job == "" || row.JobID == job) && (batch == "" || row.BatchID == batch) {
					rows = append(rows, row)
				}
			}
			if len(rows) > 0 {
				matches = append(matches, &model.StorageSnapshot{Node: source.Node, ScannedAt: source.ScannedAt, Stale: source.Stale, Jobs: rows, Resources: []model.StorageResource{}})
			}
		}
		snapshots = matches
	}
	sort.Slice(snapshots, func(i, j int) bool { return snapshots[i].Node < snapshots[j].Node })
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
	entry := c.storage.begin(id)
	if entry == nil {
		writeJSONError(w, http.StatusConflict, "another storage scan is already running")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
	defer cancel()
	result, err := c.scanStorage(ctx, id, request.External)
	if ctx.Err() != nil {
		result, err = nil, ctx.Err()
	}
	if !c.storage.finish(id, entry, result) {
		writeJSONError(w, http.StatusConflict, "storage configuration changed during scan")
		return
	}
	if err != nil {
		writeErr(w, err)
		return
	}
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
		measure := func(path string) int64 {
			info, err := purgefs.Inspect(root, path)
			var size int64
			if err == nil && info != nil {
				size, err = purgefs.Size(ctx, root, path)
			}
			if err != nil && row.Error == "" {
				row.Error = err.Error()
			}
			return size
		}
		row.ArtifactsBytes = measure(filepath.Join("artifacts", row.BatchID, row.JobID))
		row.LogsBytes = measure(filepath.Join("logs", row.JobID+".log"))
		for _, path := range attempts[row.JobID] {
			row.LogsBytes += measure(path)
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
	status, err := client.Status(ctx)
	if err != nil {
		return err
	}
	req := model.WorkerStorageRequest{StorageID: status.StorageID, ResourceRoot: node.ResourceRoot}
	if result.ExternalScanned {
		req.External, err = c.store.ListExternalResources(ctx, node.ID, nil)
		if err != nil {
			return err
		}
	}
	for _, j := range jobs {
		for _, o := range j.Outputs {
			req.Outputs = append(req.Outputs, model.StorageTarget{JobID: j.ID, BatchID: j.BatchID, JobName: j.Name, StorageID: o.StorageID, OutputDir: o.OutputDir, ExecutionIDs: o.ExecutionIDs})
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
			if jobs[i].IncompleteHistory && row.Error == "" {
				row.Error = "incomplete attempt history"
			}
		} else {
			row.Error = "missing output measurement"
		}
	}
	result.Resources = append(result.Resources, report.Resources...)
	result.Errors = report.Errors
	return nil
}
