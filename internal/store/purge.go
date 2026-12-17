package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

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

// Even a pinned node can move between storage roots across retries.
const recordedAttempts = `(SELECT count(*) FROM job_attempts a WHERE a.job_id = j.id)`
const historyMismatch = `j.attempt <> ` + recordedAttempts

const purgeEligible = `
    EXISTS (SELECT 1 FROM jobs WHERE batch_id = batches.id)
    AND (archived = 1 OR NOT EXISTS (
        SELECT 1 FROM jobs WHERE batch_id = batches.id AND status <> 'cancelled'
    ))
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

// Check history when claiming, not when resuming a confirmed purge. Even
// forced claims must keep every recorded output until a worker acknowledges it.
const purgeClaimable = purgeEligible + `
    AND (purge_pending = 1 OR (archived = 1 AND ?) OR NOT EXISTS (
        SELECT 1 FROM jobs j WHERE j.batch_id = batches.id AND ` + historyMismatch + `
    ))`

// Missing attempts may have left outputs on a different worker. Report all
// affected jobs without guessing a storage location from their latest run.
type PurgeHistoryError []model.PurgeHistoryGap

func (gaps PurgeHistoryError) Unwrap() error { return model.ErrConflict }

func (gaps PurgeHistoryError) Error() string {
	parts := make([]string, 0, len(gaps))
	for _, gap := range gaps {
		parts = append(parts, fmt.Sprintf("%s (%s) %d/%d", gap.Name, gap.JobID, gap.Recorded, gap.Attempts))
	}
	return "incomplete execution history prevents verifying all output locations: " + strings.Join(parts, ", ")
}

func (s *Store) purgeConflict(ctx context.Context, id string) error {
	rows, err := s.db.QueryContext(ctx, `SELECT j.id, j.name, j.attempt, `+recordedAttempts+
		` FROM jobs j WHERE j.batch_id=? AND `+historyMismatch+` ORDER BY j.name`, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	var gaps PurgeHistoryError
	for rows.Next() {
		var gap model.PurgeHistoryGap
		if err := rows.Scan(&gap.JobID, &gap.Name, &gap.Attempts, &gap.Recorded); err != nil {
			return err
		}
		gaps = append(gaps, gap)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(gaps) > 0 {
		return gaps
	}
	return fmt.Errorf("%w: batch must be archived or entirely cancelled, have only finished jobs and no active dependents", model.ErrConflict)
}

func (s *Store) PurgeCandidate(ctx context.Context, id string, force bool) (*model.Batch, error) {
	b, err := scanBatch(s.db.QueryRowContext(ctx, `SELECT `+batchSelectCols+` FROM batches WHERE id = ? AND `+purgeClaimable, id, force))
	if err == sql.ErrNoRows {
		return nil, s.purgeConflict(ctx, id)
	}
	return b, err
}

// Freeze the batch before the first filesystem operation. An explicitly
// confirmed cancelled batch joins the same recovery loop as other archives.
func (s *Store) ClaimPurge(ctx context.Context, id, token string, force bool) error {
	return s.claimPurge(ctx, id, token, force, false)
}

// A pending callback owns its retry window. Do not erase the receipt or
// experiment while the notification service is still trying to deliver it.
func (s *Store) ClaimAutomaticPurge(ctx context.Context, id, token string) error {
	return s.claimPurge(ctx, id, token, false, true)
}

func (s *Store) claimPurge(ctx context.Context, id, token string, force, automatic bool) error {
	if token == "" {
		return fmt.Errorf("%w: preview the batch before deletion", model.ErrConflict)
	}
	res, err := s.db.ExecContext(ctx, `UPDATE batches SET purge_pending = 1, archived = 1,
        archived_at = CASE WHEN archived = 1 THEN archived_at ELSE ? END
        WHERE id = ? AND archive_token = ?
          AND (NOT ? OR NOT EXISTS (SELECT 1 FROM notification_logs WHERE batch_id=batches.id AND status='pending'))
          AND `+purgeClaimable, model.NowUnix(), id, token, automatic, force)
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

func (s *Store) RecordPurgeError(ctx context.Context, id, token, reason string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE batches SET purge_error=? WHERE id=? AND archive_token=? AND purge_pending=1`, reason, id, token)
	return err
}

// BindOutputStorage records a verified execution marker before unlinking it.
// A replay after a lost reply must check the same storage even if the path is gone.
func (s *Store) BindOutputStorage(ctx context.Context, jobID, node, dir, storageID string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE job_attempts SET storage_id = ?
        WHERE job_id = ? AND assigned_node = ? AND output_dir = ? AND storage_id = '' AND output_removed = 0 AND EXISTS (
            SELECT 1 FROM jobs j JOIN batches b ON b.id = j.batch_id
            WHERE j.id = job_attempts.job_id AND b.purge_pending = 1
        )`, storageID, jobID, node, dir)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return fmt.Errorf("%w: output changed", model.ErrConflict)
	}
	return nil
}

// ConfirmOutputRemoval persists one worker acknowledgement. Later retries
// need not reconnect to a worker that already completed its part.
func (s *Store) ConfirmOutputRemoval(ctx context.Context, jobID, node, dir, storageID string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE job_attempts SET output_removed = 1
        WHERE job_id = ? AND assigned_node = ? AND output_dir = ? AND storage_id = ? AND EXISTS (
            SELECT 1 FROM jobs j JOIN batches b ON b.id = j.batch_id
            WHERE j.id = job_attempts.job_id AND b.purge_pending = 1
        )`, jobID, node, dir, storageID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return fmt.Errorf("%w: no matching output", model.ErrConflict)
	}
	return nil
}

// snapshotDependents runs before the FK cascade removes their edges.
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

// FinishPurge is only called after all workers and controller storage confirm
// removal. Receipts have no FK. Delete them in the same transaction as jobs.
func (s *Store) FinishPurge(ctx context.Context, id, token string) error {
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
        DELETE FROM batches WHERE id = ? AND archive_token = ? AND purge_pending = 1
          AND NOT EXISTS (
            SELECT 1 FROM job_attempts a JOIN jobs j ON j.id = a.job_id
            WHERE j.batch_id = batches.id AND a.output_removed = 0
          ) AND `+purgeEligible, id, token)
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
