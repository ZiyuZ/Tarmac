package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// Status reads counts and job rows from the same snapshot. No configs, sync
// manifests or dependency queries are needed to poll a job or the cluster.
func (s *Store) Status(ctx context.Context, batchID, jobID string, all bool) (*model.StatusSnapshot, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	out := &model.StatusSnapshot{Jobs: []model.StatusJob{}}
	if jobID == "" && batchID == "" {
		out.Nodes = []model.StatusNode{}
		rows, err := tx.QueryContext(ctx, `SELECT id,status,enabled,paused,
			CASE WHEN json_valid(gpu_snapshot_json) THEN json_array_length(gpu_snapshot_json) ELSE 0 END
			FROM nodes ORDER BY priority DESC,id ASC`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var n model.StatusNode
			if err := rows.Scan(&n.ID, &n.Status, &n.Enabled, &n.Paused, &n.GPUs); err != nil {
				return nil, err
			}
			out.Nodes = append(out.Nodes, n)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	if jobID == "" {
		out.Batches, err = statusBatches(ctx, tx, batchID)
		if err != nil {
			return nil, err
		}
	}

	where := "batch_id IN (SELECT id FROM batches WHERE archived = 0)"
	var args []any
	switch {
	case jobID != "":
		where, args = "id = ?", []any{jobID}
	case batchID != "":
		where, args = "batch_id = ?", []any{batchID}
	case !all:
		where += " AND status IN ('syncing','running','collecting')"
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,batch_id,name,status,assigned_node,execution_id,attempt,
		coalesce(progress_json,'')
		FROM jobs WHERE `+where+jobOrder, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var j model.StatusJob
		var raw string
		if err := rows.Scan(&j.ID, &j.BatchID, &j.Name, &j.Status, &j.AssignedNode, &j.ExecutionID, &j.Attempt, &raw); err != nil {
			return nil, err
		}
		if p := readProgress(raw, j.Status); p != nil {
			j.StageProgress, j.StageIndex, j.Percent = p.StageProgress, p.StageIndex, p.Percent
			j.StageETASeconds = p.StageETASeconds
		}
		out.Jobs = append(out.Jobs, j)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if jobID != "" && len(out.Jobs) == 0 {
		return nil, fmt.Errorf("%w: job %s", model.ErrNotFound, jobID)
	}
	return out, nil
}

func statusBatches(ctx context.Context, tx *sql.Tx, id string) ([]model.StatusBatch, error) {
	where := "b.archived=0"
	var args []any
	if id != "" {
		where, args = "b.id=?", []any{id}
	}
	rows, err := tx.QueryContext(ctx, `SELECT b.id,b.priority,b.paused,b.archived,b.ttl_sec,b.expires_at,coalesce(j.status,''),count(j.id)
		FROM batches b LEFT JOIN jobs j ON j.batch_id=b.id WHERE `+where+`
		GROUP BY b.id,j.status ORDER BY b.created_at DESC,b.id ASC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.StatusBatch{}
	for rows.Next() {
		var b model.StatusBatch
		var state model.JobStatus
		var count int
		if err := rows.Scan(&b.ID, &b.Priority, &b.Paused, &b.Archived, &b.TTLSec, &b.ExpiresAt, &state, &count); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].ID != b.ID {
			b.Counts = make(map[model.JobStatus]int)
			out = append(out, b)
		}
		if count > 0 {
			out[len(out)-1].Counts[state] = count
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if id != "" && len(out) == 0 {
		return nil, fmt.Errorf("%w: batch %s", model.ErrNotFound, id)
	}
	return out, nil
}
