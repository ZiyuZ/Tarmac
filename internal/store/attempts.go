package store

import (
	"context"
	"fmt"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

const attemptColumns = `attempt, execution_id, status, assigned_node, exit_code, failure_reason, started_at, finished_at`

func (s *Store) ListJobAttempts(ctx context.Context, jobID string) ([]model.JobAttempt, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+attemptColumns+`, failure_kind, storage_id, output_dir, output_removed, config_revision FROM job_attempts
		WHERE job_id = ? ORDER BY attempt`, jobID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.JobAttempt{}
	for rows.Next() {
		var a model.JobAttempt
		if err := rows.Scan(&a.Attempt, &a.ExecutionID, &a.Status, &a.AssignedNode, &a.ExitCode,
			&a.FailureReason, &a.StartedAt, &a.FinishedAt, &a.FailureKind, &a.StorageID, &a.OutputDir, &a.OutputRemoved, &a.ConfigRevision); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// persistJob commits the terminal outcome and the next visible job state
// together. A cancelled queue entry without an execution ID owns no attempt.
// Running progress updates stay on the single-statement path.
func (s *Store) persistJob(ctx context.Context, j *model.Job, write func(context.Context, executor, *model.Job) error) error {
	if j == nil || !j.Status.IsTerminal() || j.Attempt < 1 || j.ExecutionID == "" {
		return write(ctx, s.db, j)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := write(ctx, tx, j); err != nil {
		return err
	}
	// A delayed acknowledgement or a later edit must never replace the
	// original cause of a failure.
	_, err = tx.ExecContext(ctx, `INSERT INTO job_attempts (job_id, `+attemptColumns+`, failure_kind, storage_id, output_dir, config_revision)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(job_id, attempt) DO NOTHING`,
		j.ID, j.Attempt, j.ExecutionID, j.Status, j.AssignedNode, j.ExitCode, j.FailureReason, j.StartedAt, j.FinishedAt, j.FailureKind, j.StorageID, j.OutputDir, j.ConfigRevision)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// RequeueFailedJob records a failed attempt without exposing a terminal job
// to the scheduler or notification system while an automatic retry remains.
func (s *Store) RequeueFailedJob(ctx context.Context, job *model.Job) error {
	if job == nil || job.Status != model.JobStatusFailed || job.Attempt < 1 || job.ExecutionID == "" {
		return fmt.Errorf("%w: expected a failed execution", model.ErrInvalidInput)
	}
	queued := *job
	queued.ResetForQueue()
	queued.FailureReason = job.FailureReason
	queued.FailureKind = job.FailureKind
	err := s.persistJob(ctx, job, func(ctx context.Context, db executor, _ *model.Job) error {
		return updateJob(ctx, db, &queued)
	})
	if err == nil {
		*job = queued
	}
	return err
}

// RequeueRestartedJob records the stopped attempt and resets the job for
// immediate re-dispatch with a fresh retry budget, without exposing a terminal
// state to dependents or notifications.
func (s *Store) RequeueRestartedJob(ctx context.Context, job *model.Job) error {
	if job == nil || !job.Status.IsTerminal() || job.Attempt < 1 || job.ExecutionID == "" {
		return fmt.Errorf("%w: expected a completed execution", model.ErrInvalidInput)
	}
	queued := *job
	queued.RetryBase = job.Attempt
	queued.ResetForQueue()
	err := s.persistJob(ctx, job, func(ctx context.Context, db executor, _ *model.Job) error {
		return updateJob(ctx, db, &queued)
	})
	if err == nil {
		*job = queued
	}
	return err
}
