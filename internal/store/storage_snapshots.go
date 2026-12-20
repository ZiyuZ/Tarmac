package store

import (
	"context"
	"encoding/json"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// ListStorageSnapshots loads all persisted storage snapshots.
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
			stale     int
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
		snap.Stale = stale != 0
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

// SaveStorageSnapshot upserts a node (or controller when Node == "") snapshot.
func (s *Store) SaveStorageSnapshot(ctx context.Context, snap *model.StorageSnapshot) error {
	if snap == nil {
		return nil
	}
	data, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	stale := 0
	if snap.Stale {
		stale = 1
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO storage_snapshots (node_id, scanned_at, stale, snapshot_json)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(node_id) DO UPDATE SET
			scanned_at = excluded.scanned_at,
			stale = excluded.stale,
			snapshot_json = excluded.snapshot_json
	`, snap.Node, snap.ScannedAt, stale, string(data))
	return err
}

// MarkStorageSnapshotStale marks an existing persisted snapshot as stale without deleting it.
func (s *Store) MarkStorageSnapshotStale(ctx context.Context, nodeID string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE storage_snapshots SET stale = 1 WHERE node_id = ?`, nodeID)
	return err
}

// DeleteStorageSnapshot removes a persisted snapshot (e.g. when a node is removed).
func (s *Store) DeleteStorageSnapshot(ctx context.Context, nodeID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM storage_snapshots WHERE node_id = ?`, nodeID)
	return err
}
