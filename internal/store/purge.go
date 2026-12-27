package store

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func checkNotPurging(ctx context.Context, tx *sql.Tx, batchID string) error {
	var pending bool
	err := tx.QueryRowContext(ctx, `SELECT purge_pending OR EXISTS (
        SELECT 1 FROM jobs j JOIN job_deps d ON j.id = d.job_id
        JOIN jobs p ON p.id = d.depends_on_job_id JOIN batches b ON b.id = p.batch_id
        WHERE j.batch_id = ? AND b.purge_pending = 1)
        FROM batches WHERE id = ?`, batchID, batchID).Scan(&pending)
	if err != nil {
		return err
	}
	if pending {
		return fmt.Errorf("%w: batch or dependency is pending deletion", model.ErrConflict)
	}
	return nil
}

const purgeEligible = `
    EXISTS (SELECT 1 FROM jobs WHERE batch_id = batches.id)
    AND NOT EXISTS (
        SELECT 1 FROM jobs j WHERE j.batch_id = batches.id
          AND j.status NOT IN ('succeeded','failed','cancelled','blocked')
    )
    AND NOT EXISTS (
        SELECT 1 FROM jobs j JOIN job_deps d ON j.id = d.depends_on_job_id
        JOIN jobs child ON child.id = d.job_id
        WHERE j.batch_id = batches.id AND child.batch_id <> batches.id
          AND child.status NOT IN ('succeeded','failed','cancelled','blocked')
    )`

func (s *Store) PurgeCandidate(ctx context.Context, id string) (*model.Batch, error) {
	b, err := scanBatch(s.db.QueryRowContext(ctx, `SELECT `+batchSelectCols+` FROM batches WHERE id = ? AND `+purgeEligible, id))
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("%w: batch must be non-empty, have only finished jobs and no active dependents", model.ErrConflict)
	}
	return b, err
}

// Retention may have been cleared while the controller was building the plan.
// An automatic cleanup must also leave pending callbacks time to finish.
func (s *Store) ClaimPurge(ctx context.Context, b *model.Batch, automatic bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE batches SET purge_pending = 1, archived = 1,
        archived_at = CASE WHEN archived = 1 THEN archived_at ELSE ? END
        WHERE id = ? AND created_at = ? AND archived = ? AND archived_at = ? AND ttl_sec = ? AND expires_at = ?
          AND (NOT ? OR (archived = 1 AND NOT EXISTS (
              SELECT 1 FROM notification_logs WHERE batch_id = batches.id AND status = 'pending'
          )))
          AND `+purgeEligible, model.NowUnix(), b.ID, b.CreatedAt, b.Archived, b.ArchivedAt, b.TTLSec, b.ExpiresAt, automatic)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return fmt.Errorf("%w: batch changed or still in use", model.ErrConflict)
	}
	return nil
}

func (s *Store) RecordPurgeError(ctx context.Context, id, reason string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE batches SET purge_error=? WHERE id=? AND purge_pending=1`, reason, id)
	return err
}

func (s *Store) ConfirmOutputRemoval(ctx context.Context, jobID, node, dir string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE job_attempts SET output_removed = 1
        WHERE job_id = ? AND assigned_node = ? AND output_dir = ? AND EXISTS (
            SELECT 1 FROM jobs j JOIN batches b ON b.id = j.batch_id
            WHERE j.id = job_attempts.job_id AND b.purge_pending = 1
        )`, jobID, node, dir)
	return err
}

func snapshotDependents(ctx context.Context, tx *sql.Tx, batchID string) error {
	rows, err := tx.QueryContext(ctx, `SELECT DISTINCT child.id FROM jobs parent
		JOIN job_deps d ON parent.id=d.depends_on_job_id
		JOIN jobs child ON child.id=d.job_id
		WHERE parent.batch_id=? AND child.batch_id<>?`, batchID, batchID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		job, err := getJob(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := snapshotJobConfig(ctx, tx, job, job.Config()); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE jobs SET config_revision=?,updated_at=? WHERE id=?`, job.ConfigRevision, job.UpdatedAt, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) FinishPurge(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM notification_logs WHERE event_type <> 'test'
        AND (batch_id = ? OR job_id IN (SELECT id FROM jobs WHERE batch_id = ?))`, id, id); err != nil {
		return err
	}
	if err := snapshotDependents(ctx, tx, id); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `
        DELETE FROM batches WHERE id = ? AND purge_pending = 1
          AND NOT EXISTS (
            SELECT 1 FROM job_attempts a JOIN jobs j ON j.id = a.job_id
            WHERE j.batch_id = batches.id AND a.output_removed = 0 AND a.output_dir <> ''
          ) AND `+purgeEligible, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return fmt.Errorf("%w: no matching pending archive", model.ErrConflict)
	}
	return tx.Commit()
}
