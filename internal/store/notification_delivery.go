package store

import (
	"context"
	"encoding/json"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// UnreportedJobs reads the current attempts and their receipts in one snapshot.
// All policies share the same identity. Pending receipts own their retries and
// terminal receipts (including expired and archived ones) must never be replayed.
// Only fetch the job fields needed by the notification engine.
func (s *Store) UnreportedJobs(ctx context.Context, batchID string) ([]*model.Job, error) {
	rows, err := s.db.QueryContext(ctx, `
		WITH covered AS MATERIALIZED (
			SELECT item.value ->> 'id' AS id, item.value ->> 'attempt' AS attempt,
				COALESCE(item.value ->> 'execution_id', '') AS execution_id, item.value ->> 'status' AS status
			FROM notification_logs l CROSS JOIN json_each(l.payload, '$.jobs') item
			WHERE l.batch_id = ? AND l.event_type IN ('job_done', 'failure_batch', 'batch_summary')
		)
		SELECT j.id, j.name, j.status, j.attempt, j.execution_id, j.assigned_node, j.exit_code, j.failure_reason, j.failure_kind, j.finished_at, j.silent_cancel
		FROM jobs j LEFT JOIN covered c USING (id, attempt, execution_id, status)
		WHERE j.batch_id = ? AND c.id IS NULL
		ORDER BY j.created_at, j.id`, batchID, batchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []*model.Job
	for rows.Next() {
		j := &model.Job{BatchID: batchID}
		if err := rows.Scan(&j.ID, &j.Name, &j.Status, &j.Attempt, &j.ExecutionID, &j.AssignedNode, &j.ExitCode, &j.FailureReason, &j.FailureKind, &j.FinishedAt, &j.SilentCancel); err != nil {
			return nil, err
		}
		if !j.CancelAcknowledged() {
			jobs = append(jobs, j)
		}
	}
	return jobs, rows.Err()
}

// HasPendingTarget keeps new events behind an unavailable recipient, so an
// outage costs one delivery attempt per retry interval instead of one per job.
func (s *Store) HasPendingTarget(ctx context.Context, name, target string) (bool, error) {
	var waiting bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM notification_logs
		WHERE status='pending' AND notifier_name=? AND (payload ->> 'target')=?)`, name, target).Scan(&waiting)
	return waiting, err
}

// PendingJobs selects only attempts that still belong to this delivery.
// Read the small identity fields in SQL instead of loading full job configs.
func (s *Store) PendingJobs(ctx context.Context, id int64) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT j.id FROM notification_logs l
		JOIN batches b ON b.id=l.batch_id
		CROSS JOIN json_each(l.payload,'$.jobs') item
		JOIN jobs j ON j.id=(item.value ->> 'id') AND j.batch_id=b.id
		WHERE l.id=? AND l.status='pending' AND b.purge_pending=0 AND b.notify_on <> 'none'
		AND b.notifier_ref=l.notifier_name || COALESCE(':' || (l.payload ->> 'target'),'')
		AND j.attempt=(item.value ->> 'attempt') AND j.execution_id=(item.value ->> 'execution_id')
		AND j.status=(item.value ->> 'status')`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make(map[string]bool)
	for rows.Next() {
		var job string
		if err := rows.Scan(&job); err != nil {
			return nil, err
		}
		ids[job] = true
	}
	return ids, rows.Err()
}

// FinishNotifications updates all receipts for a single delivery atomically.
// Keep each original payload for per-batch, per-attempt deduplication.
func (s *Store) FinishNotifications(ctx context.Context, ids []int64, status, detail string) error {
	if len(ids) == 0 {
		return nil
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if status == "sent" {
		if _, err = tx.ExecContext(ctx, `UPDATE batches SET summary_cursor_at=? WHERE id IN (
		SELECT batch_id FROM notification_logs WHERE status='pending' AND event_type='batch_summary'
		AND id IN (SELECT value FROM json_each(?)))`, model.NowUnix(), string(raw)); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE notification_logs SET status=?, error=?
		WHERE status='pending' AND id IN (SELECT value FROM json_each(?))`, status, detail, string(raw)); err != nil {
		return err
	}
	return tx.Commit()
}
