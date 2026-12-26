package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// --- External Resources ---

func (s *Store) ListExternalResources(ctx context.Context, node string, project *string) ([]model.ExternalResource, error) {
	query := "SELECT project, name, path FROM external_resources WHERE node_id = ?"
	args := []any{node}
	if project != nil {
		query += " AND project = ?"
		args = append(args, *project)
	}
	rows, err := s.db.QueryContext(ctx, query+" ORDER BY project, name", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.ExternalResource{}
	for rows.Next() {
		var entry model.ExternalResource
		if err := rows.Scan(&entry.Project, &entry.Name, &entry.Path); err != nil {
			return nil, err
		}
		out = append(out, entry)
	}
	return out, rows.Err()
}

func (s *Store) SaveExternalResource(ctx context.Context, node string, ref model.ExternalResource) error {
	if (ref.Project != "" && !model.ValidProjectName(ref.Project)) || !model.ValidExternalName(ref.Name) || !model.ValidExternalPath(ref.Path) {
		return fmt.Errorf("%w: expected a resource name and an absolute path on the node", model.ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO external_resources(node_id, project, name, path) VALUES(?, ?, ?, ?)
		ON CONFLICT(node_id, project, name) DO UPDATE SET path = excluded.path`,
		node, ref.Project, ref.Name, ref.Path); err != nil {
		return err
	}
	refs, err := visibleReferences(ctx, tx, node, ref.Project, false)
	if err != nil {
		return err
	}
	paths := make(map[string]string, len(refs))
	for _, entry := range refs {
		paths[entry.Name] = entry.Path
	}
	data, err := json.Marshal(paths)
	if err != nil {
		return err
	}
	if len(data) > 60*1024 {
		return fmt.Errorf("%w: external resource paths exceed 60 KiB for this scope", model.ErrInvalidInput)
	}
	return tx.Commit()
}

func (s *Store) UnlinkExternalResource(ctx context.Context, node string, ref model.ExternalResource) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM external_resources
		WHERE node_id = ? AND project = ? AND name = ?`, node, ref.Project, ref.Name)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return fmt.Errorf("%w: external resource %q", model.ErrNotFound, ref.Name)
	}
	return nil
}

func (s *Store) VisibleReferences(ctx context.Context, node, project string) ([]model.ExternalResource, error) {
	return visibleReferences(ctx, s.db, node, project, true)
}

func visibleReferences(ctx context.Context, db querier, node, project string, includeShared bool) ([]model.ExternalResource, error) {
	rows, err := db.QueryContext(ctx, `SELECT project, name, path FROM external_resources
		WHERE node_id = ? AND (project = ? OR (? AND project = '')) ORDER BY project, name`, node, project, includeShared)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var refs []model.ExternalResource
	for rows.Next() {
		var ref model.ExternalResource
		if err := rows.Scan(&ref.Project, &ref.Name, &ref.Path); err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	return refs, rows.Err()
}

// --- Storage Usage & Snapshots ---

type StorageJob struct {
	ID, BatchID, Name, WorkDir string
	Status                     model.JobStatus
	Archived                   bool
	Outputs                    []string
}

func (s *Store) StorageJobs(ctx context.Context, node string) ([]StorageJob, error) {
	const meta = `j.id, j.batch_id, j.name, j.status, b.archived, `
	const from = ` FROM jobs j JOIN batches b ON b.id = j.batch_id `
	query := "SELECT " + meta + "j.work_dir" + from + "ORDER BY j.id"
	var args []any
	var job StorageJob
	var dir string
	var attempt int

	dest := []any{&job.ID, &job.BatchID, &job.Name, &job.Status, &job.Archived, &job.WorkDir}
	if node != "" {
		query = `WITH executions AS (
			SELECT job_id, attempt, assigned_node, output_dir, output_removed, config_revision
			FROM job_attempts
			UNION ALL
			SELECT j.id, j.attempt, j.assigned_node, COALESCE(j.output_dir,''), 0, j.config_revision
			FROM jobs j WHERE j.assigned_node <> '' AND NOT EXISTS (
				SELECT 1 FROM job_attempts a WHERE a.job_id = j.id AND a.attempt = j.attempt
			)
		)
		SELECT ` + meta + `COALESCE(json_extract(r.config_json,'$.work_dir'), j.work_dir),
			x.output_dir, x.attempt` + from + `
		JOIN executions x ON x.job_id=j.id
		LEFT JOIN job_revisions r ON r.job_id=j.id AND r.revision=x.config_revision
		WHERE x.assigned_node=? AND x.output_removed=0
		ORDER BY j.id, x.output_dir, x.attempt`
		args = append(args, node)
		dest = append(dest, &dir, &attempt)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jobs := []StorageJob{}
	var current *StorageJob
	var latest int
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		if current == nil || current.ID != job.ID {
			jobs = append(jobs, job)
			current = &jobs[len(jobs)-1]
			latest = 0
		}
		if node == "" || dir == "" {
			continue
		}
		if attempt > latest {
			current.WorkDir = job.WorkDir
			latest = attempt
		}
		if len(current.Outputs) == 0 || current.Outputs[len(current.Outputs)-1] != dir {
			current.Outputs = append(current.Outputs, dir)
		}
	}
	return jobs, rows.Err()
}

func (s *Store) ListStorageSnapshots(ctx context.Context) ([]*model.StorageSnapshot, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT node_id, scanned_at, stale, snapshot_json FROM storage_snapshots ORDER BY node_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*model.StorageSnapshot
	for rows.Next() {
		var (
			nodeID    string
			scannedAt int64
			stale     bool
			raw       string
		)
		if err := rows.Scan(&nodeID, &scannedAt, &stale, &raw); err != nil {
			return nil, err
		}
		var snap model.StorageSnapshot
		if err := json.Unmarshal([]byte(raw), &snap); err != nil {
			continue
		}
		snap.Node = nodeID
		if snap.ScannedAt == 0 {
			snap.ScannedAt = scannedAt
		}
		snap.Stale = stale
		if snap.Jobs == nil {
			snap.Jobs = []model.StorageJob{}
		}
		if snap.Resources == nil {
			snap.Resources = []model.StorageResource{}
		}
		out = append(out, &snap)
	}
	return out, rows.Err()
}

func (s *Store) SaveStorageSnapshot(ctx context.Context, snap *model.StorageSnapshot) error {
	if snap == nil {
		return nil
	}
	data, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO storage_snapshots (node_id, scanned_at, stale, snapshot_json)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(node_id) DO UPDATE SET
			scanned_at = excluded.scanned_at,
			stale = excluded.stale,
			snapshot_json = excluded.snapshot_json`,
		snap.Node, snap.ScannedAt, snap.Stale, string(data))
	return err
}

func (s *Store) MarkStorageSnapshotStale(ctx context.Context, nodeID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE storage_snapshots SET stale = 1 WHERE node_id = ?`, nodeID)
	return err
}

func (s *Store) DeleteStorageSnapshot(ctx context.Context, nodeID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM storage_snapshots WHERE node_id = ?`, nodeID)
	return err
}
