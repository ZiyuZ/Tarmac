package store

import (
	"context"
	"encoding/json"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// SchedulingSnapshot reads candidates, reservations and dependency outcomes
// together. A concurrent requeue cannot fall between two status queries.
func (s *Store) SchedulingSnapshot(ctx context.Context) (queued, related []*model.Job, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	queued, err = listJobs(ctx, tx, JobFilter{Status: model.JobStatusQueued})
	if err != nil || len(queued) == 0 {
		return nil, nil, err
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT id, status, assigned_node, assigned_gpus_json, sync_summary_json
		FROM jobs WHERE status IN ('syncing', 'running', 'collecting')
		UNION ALL
		SELECT id, status, '', '[]', '' FROM jobs WHERE id IN (
			SELECT d.depends_on_job_id FROM jobs q
			CROSS JOIN job_deps d ON d.job_id = q.id
			WHERE q.status = 'queued'
		) AND status NOT IN ('queued', 'syncing', 'running', 'collecting')`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	for rows.Next() {
		j := new(model.Job)
		var devices, summary string
		if err := rows.Scan(&j.ID, &j.Status, &j.AssignedNode, &devices, &summary); err != nil {
			return nil, nil, err
		}
		if err := json.Unmarshal([]byte(devices), &j.AssignedGPUs); err != nil {
			return nil, nil, err
		}
		if summary != "" {
			if err := json.Unmarshal([]byte(summary), &j.SyncSummary); err != nil {
				return nil, nil, err
			}
		}
		related = append(related, j)
	}
	return queued, related, rows.Err()
}
