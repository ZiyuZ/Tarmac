package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// Store helpers work with a database connection or a transaction.
type querier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type executor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// JobSubmission keeps omitted options distinct until the batch defaults
// have been read inside the submission transaction.
type JobSubmission struct {
	Job     *model.Job
	Options model.JobOptions
}

// SubmitJobs appends jobs atomically, creating the batch only if it does not exist.
// On success DependsOn contains resolved, unique job IDs in request order.
// The returned batch is non-nil only if it was restored from the archive.
func (s *Store) SubmitJobs(ctx context.Context, batch *model.Batch, jobs []JobSubmission) (*model.Batch, error) {
	if len(jobs) == 0 {
		return nil, fmt.Errorf("%w: jobs list is required", model.ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	if err := insertBatch(ctx, tx, batch, true); err != nil {
		return nil, err
	}
	stored, err := getBatch(ctx, tx, batch.ID)
	if err != nil {
		return nil, err
	}
	if err := validateBatchNotifier(ctx, tx, batch, stored); err != nil {
		return nil, err
	}

	if err := insertJobs(ctx, tx, stored, jobs); err != nil {
		return nil, err
	}
	return commitQueuedJobs(ctx, tx, batch.ID)
}

func insertJobs(ctx context.Context, tx *sql.Tx, batch *model.Batch, jobs []JobSubmission) error {
	// Insert every name before resolving references, including forward references.
	for _, sub := range jobs {
		job, options := sub.Job, sub.Options
		if job == nil || job.BatchID != batch.ID {
			return fmt.Errorf("%w: expected jobs for batch %s", model.ErrInvalidInput, batch.ID)
		}
		if options.WorkDir == nil && job.WorkDir == "" {
			options.WorkDir = &batch.ProjectDir
		}
		if err := options.Apply(job); err != nil {
			return err
		}
		if err := insertJob(ctx, tx, job); err != nil {
			return err
		}
	}
	for _, sub := range jobs {
		if err := insertDependencies(ctx, tx, sub.Job); err != nil {
			return err
		}
	}
	return nil
}

func insertDependencies(ctx context.Context, tx *sql.Tx, job *model.Job) error {
	batchID := job.BatchID
	seen := make(map[string]bool)
	deps := make([]string, 0, len(job.DependsOn))
	for _, ref := range job.DependsOn {
		// Local names take precedence over IDs, which may reference other batches.
		var id string
		err := tx.QueryRowContext(ctx, `
				SELECT id FROM jobs WHERE (batch_id = ? AND name = ?) OR id = ?
				ORDER BY (batch_id = ? AND name = ?) DESC LIMIT 1`,
			batchID, ref, ref, batchID, ref).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: job %q depends on unknown job %q", model.ErrInvalidInput, job.Name, ref)
		}
		if err != nil {
			return err
		}
		if seen[id] {
			continue
		}
		if err := addJobDep(ctx, tx, job.ID, id); err != nil {
			return fmt.Errorf("job %q depends on %q: %w", job.Name, ref, err)
		}
		seen[id] = true
		deps = append(deps, id)
	}
	job.DependsOn = deps
	return nil
}

// Existing batches retain their policy. Check the stored destination in the
// same transaction as submission so an append cannot silently switch agents.
func validateBatchNotifier(ctx context.Context, tx *sql.Tx, requested, stored *model.Batch) error {
	policy, ref := stored.NotifyOn, stored.NotifierRef
	name, target := model.ParseNotifierRef(ref)
	if requested.NotifierRef != "" && requested.NotifierRef != ref {
		wantName, wantTarget := model.ParseNotifierRef(requested.NotifierRef)
		if wantName != name || wantTarget != target {
			return fmt.Errorf("%w: this batch has a different notifier_ref. Edit the batch recipient explicitly or create a new batch", model.ErrConflict)
		}
	}
	if policy == model.NotifyNone && requested.NotifierRef != "" && requested.NotifyOn != model.NotifyNone {
		return fmt.Errorf("%w: notifications are disabled for this batch. Edit the batch notification policy or create a new batch", model.ErrConflict)
	}
	if policy == model.NotifyNone || ref == "" {
		return nil
	}
	return validateDestination(ctx, tx, name, target)
}

func validateDestination(ctx context.Context, tx *sql.Tx, name, target string) error {
	if name == "" {
		return fmt.Errorf("%w: notifier_ref requires a notifier name", model.ErrInvalidInput)
	}
	notifier, err := getNotifier(ctx, tx, name)
	if errors.Is(err, model.ErrNotFound) {
		return fmt.Errorf("%w: notifier %q is not registered", model.ErrInvalidInput, name)
	}
	if err != nil {
		return err
	}
	return notifier.ValidateTarget(target)
}

// SetBatchNotifier changes only the delivery route and any explicitly supplied
// policy. Retention uses updated_at as the restore time. Leave it and all
// completed receipts untouched.
func (s *Store) SetBatchNotifier(ctx context.Context, id, ref string, policy *model.NotifyPolicy) (*model.Batch, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	batch, err := getBatch(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if batch.PurgePending {
		return nil, fmt.Errorf("%w: batch is pending deletion", model.ErrConflict)
	}
	name, target := model.ParseNotifierRef(ref)
	if err := validateDestination(ctx, tx, name, target); err != nil {
		return nil, err
	}
	oldRef, oldPolicy := batch.NotifierRef, batch.NotifyOn
	batch.NotifierRef = name
	if target != "" {
		batch.NotifierRef += ":" + target
	}
	if policy != nil {
		batch.NotifyOn = *policy
	}
	if oldRef != batch.NotifierRef || oldPolicy != batch.NotifyOn {
		// A route change must not forward the old backlog, even after switching back.
		if _, err := tx.ExecContext(ctx, `UPDATE notification_logs SET status='skipped' WHERE batch_id=? AND status='pending'`, id); err != nil {
			return nil, err
		}
	}
	if _, err := tx.ExecContext(ctx, "UPDATE batches SET notifier_ref = ?, notify_on = ? WHERE id = ?",
		batch.NotifierRef, batch.NotifyOn, id); err != nil {
		return nil, err
	}
	return batch, tx.Commit()
}

// RetryJob resets a terminal job and restores its batch in a single transaction.
// As with SubmitJobs, a nil batch means it was already active.
func (s *Store) RetryJob(ctx context.Context, id string) (*model.Job, *model.Batch, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	job, err := getJob(ctx, tx, id)
	if err != nil {
		return nil, nil, err
	}
	if !job.Status.IsTerminal() {
		return nil, nil, fmt.Errorf("%w: cannot retry job in status %q", model.ErrConflict, job.Status)
	}
	// A manual restart gets its own retry budget. Attempt remains the
	// monotonic identifier used for logs, history and notification receipts.
	job.RetryBase = job.Attempt
	job.ResetForQueue()
	if err := updateJob(ctx, tx, job); err != nil {
		return nil, nil, err
	}
	restored, err := commitQueuedJobs(ctx, tx, job.BatchID)
	if err != nil {
		return nil, nil, err
	}
	return job, restored, nil
}

func commitQueuedJobs(ctx context.Context, tx *sql.Tx, batchID string) (*model.Batch, error) {
	if err := checkNotPurging(ctx, tx, batchID); err != nil {
		return nil, err
	}
	// A retry or append invalidates a cancelled-batch preview even if the
	// newly queued work is cancelled again before the user confirms.
	if _, err := tx.ExecContext(ctx, `UPDATE batches SET archive_token=hex(randomblob(16))
        WHERE id=? AND archived=0`, batchID); err != nil {
		return nil, err
	}
	restored, err := scanBatch(tx.QueryRowContext(ctx, `
		UPDATE batches SET archived = 0, archived_at=0, archive_token=hex(randomblob(16)), updated_at = ?
		WHERE id = ? AND archived = 1 RETURNING `+batchSelectCols, model.NowUnix(), batchID))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return restored, nil
}
