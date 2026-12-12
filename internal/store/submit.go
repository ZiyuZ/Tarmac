package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// The insert helpers run against either the default connection or a submission transaction.
type executor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// SubmitJobs appends jobs atomically, creating the batch only if it does not exist.
// On success DependsOn contains resolved, unique job IDs in request order.
func (s *Store) SubmitJobs(ctx context.Context, batch *model.Batch, jobs []*model.Job) error {
	if len(jobs) == 0 {
		return fmt.Errorf("%w: jobs list is required", model.ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := insertBatch(ctx, tx, batch, true); err != nil {
		return err
	}
	if err := validateBatchNotifier(ctx, tx, batch); err != nil {
		return err
	}

	// Insert every name before resolving references, including forward references.
	for _, job := range jobs {
		if job == nil || job.BatchID != batch.ID {
			return fmt.Errorf("%w: expected jobs for batch %s", model.ErrInvalidInput, batch.ID)
		}
		if err := insertJob(ctx, tx, job); err != nil {
			return err
		}
	}
	for _, job := range jobs {
		if len(job.DependsOn) == 0 {
			continue
		}
		seen := make(map[string]bool)
		var deps []string
		for _, ref := range job.DependsOn {
			// Local names take precedence over IDs, which may reference other batches.
			var id string
			err := tx.QueryRowContext(ctx, `
				SELECT id FROM jobs WHERE (batch_id = ? AND name = ?) OR id = ?
				ORDER BY (batch_id = ? AND name = ?) DESC LIMIT 1`,
				batch.ID, ref, ref, batch.ID, ref).Scan(&id)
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
	}
	return tx.Commit()
}

// Existing batches retain their policy. Check the stored destination in the
// same transaction as submission so an append cannot silently switch agents.
func validateBatchNotifier(ctx context.Context, tx *sql.Tx, requested *model.Batch) error {
	var policy model.NotifyPolicy
	var ref string
	if err := tx.QueryRowContext(ctx, "SELECT notify_on, notifier_ref FROM batches WHERE id = ?", requested.ID).Scan(&policy, &ref); err != nil {
		return err
	}
	name, target := model.ParseNotifierRef(ref)
	if requested.NotifierRef != "" && requested.NotifierRef != ref {
		wantName, wantTarget := model.ParseNotifierRef(requested.NotifierRef)
		if wantName != name || wantTarget != target {
			return fmt.Errorf("%w: this batch has a different notifier_ref. Create a new batch for this destination", model.ErrConflict)
		}
	}
	if policy == model.NotifyNone && requested.NotifierRef != "" && requested.NotifyOn != model.NotifyNone {
		return fmt.Errorf("%w: notifications are disabled for this batch. Create a new batch to receive notifications", model.ErrConflict)
	}
	if policy == model.NotifyNone || ref == "" {
		return nil
	}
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
