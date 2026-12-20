package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// --- Batches CRUD ---

// CreateBatch inserts a new batch.
func (s *Store) CreateBatch(ctx context.Context, b *model.Batch) error {
	return insertBatch(ctx, s.db, b, false)
}

func insertBatch(ctx context.Context, db executor, b *model.Batch, ifMissing bool) error {
	if b == nil || b.ID == "" {
		return fmt.Errorf("%w: batch id is required", model.ErrInvalidInput)
	}
	if b.TTLSec < 0 || b.TTLSec > math.MaxInt64/int64(time.Second) {
		return fmt.Errorf("%w: ttl_sec must be a non-negative duration in whole seconds", model.ErrInvalidInput)
	}
	now := model.NowUnix()
	if b.CreatedAt == 0 {
		b.CreatedAt = now
	}
	if b.UpdatedAt == 0 {
		b.UpdatedAt = now
	}
	if b.OnFailure == "" {
		b.OnFailure = model.OnFailureContinue
	}
	if b.NotifyOn == "" {
		b.NotifyOn = model.NotifySmart
	}
	if b.NotifyDebounceSec == 0 {
		b.NotifyDebounceSec = 30
	}

	query := `
		INSERT INTO batches (
			id, project_dir, priority, on_failure, notify_on, notifier_ref,
			notify_debounce_sec, summary_cursor_at, archived, created_at, updated_at, paused, ttl_sec, archived_at, archive_token
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CASE WHEN ? THEN ? ELSE 0 END,
			hex(randomblob(16)))`
	if ifMissing {
		query += " ON CONFLICT(id) DO NOTHING"
	}
	_, err := db.ExecContext(ctx, query,
		b.ID, b.ProjectDir, b.Priority, string(b.OnFailure), string(b.NotifyOn), b.NotifierRef,
		b.NotifyDebounceSec, b.SummaryCursorAt, boolToInt(b.Archived), b.CreatedAt, b.UpdatedAt, b.Paused, b.TTLSec, b.Archived, now,
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return fmt.Errorf("%w: batch %s", model.ErrAlreadyExists, b.ID)
		}
		return err
	}
	return nil
}

const batchSelectCols = `id, project_dir, priority, on_failure, notify_on, notifier_ref,
	notify_debounce_sec, summary_cursor_at, archived, created_at, updated_at, archived_at, archive_token, purge_pending, purge_error, paused, ttl_sec, expires_at`

// GetBatch fetches a batch by ID.
func (s *Store) GetBatch(ctx context.Context, id string) (*model.Batch, error) {
	return getBatch(ctx, s.db, id)
}

func getBatch(ctx context.Context, db querier, id string) (*model.Batch, error) {
	row := db.QueryRowContext(ctx, `SELECT `+batchSelectCols+` FROM batches WHERE id = ?`, id)
	b, err := scanBatch(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: batch %s", model.ErrNotFound, id)
	}
	return b, err
}

// SetBatchPaused gates future dispatches, including appends and retries.
// Preserve updated_at, which is used as the last restore time by retention.
func (s *Store) SetBatchPaused(ctx context.Context, id string, paused bool) (*model.Batch, error) {
	b, err := scanBatch(s.db.QueryRowContext(ctx, `
		UPDATE batches SET paused = ? WHERE id = ? AND archived = 0 AND purge_pending = 0
		RETURNING `+batchSelectCols, paused, id))
	if errors.Is(err, sql.ErrNoRows) {
		if _, err := s.GetBatch(ctx, id); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%w: restore the archived batch before changing scheduling", model.ErrConflict)
	}
	return b, err
}

// ListBatches returns batches optionally filtered by archived state.
func (s *Store) ListBatches(ctx context.Context, archived *bool) ([]*model.Batch, error) {
	query := `SELECT ` + batchSelectCols + ` FROM batches`
	var args []any
	if archived != nil {
		query += ` WHERE archived = ?`
		args = append(args, boolToInt(*archived))
	}
	query += ` ORDER BY created_at DESC, id ASC`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var batches []*model.Batch
	for rows.Next() {
		b, err := scanBatch(rows)
		if err != nil {
			return nil, err
		}
		batches = append(batches, b)
	}
	return batches, rows.Err()
}

// ArchiveCompletedBatches checks eligibility atomically with the write.
// Nil ids means all batches, an empty list means none. Automatic archival
// also checks the cutoff against the last restore (batch updated_at) and
// each job's finish time, or its final update if no finish time was recorded.
func (s *Store) ArchiveCompletedBatches(ctx context.Context, ids []string, cutoff *int64) ([]string, error) {
	return s.archiveCompleted(ctx, ids, cutoff, false)
}

// ArchiveEphemeral runs on the final transition and on recovery after a restart.
// The deadline is anchored to completion, even if the controller was offline.
func (s *Store) ArchiveEphemeral(ctx context.Context, ids []string) ([]string, error) {
	return s.archiveCompleted(ctx, ids, nil, true)
}

func (s *Store) archiveCompleted(ctx context.Context, ids []string, cutoff *int64, ephemeral bool) ([]string, error) {
	filter, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	now := model.NowUnix()
	rows, err := s.db.QueryContext(ctx, `
		UPDATE batches SET archived = 1, archived_at = ?, archive_token = hex(randomblob(16)), updated_at = ?,
		  expires_at = CASE WHEN ttl_sec > 0 THEN (
		    SELECT CASE WHEN MIN(status IN ('succeeded','cancelled'))
		      THEN MAX(CASE WHEN finished_at > 0 THEN finished_at ELSE updated_at END) + batches.ttl_sec
		      ELSE 0 END FROM jobs WHERE batch_id = batches.id
		  ) ELSE 0 END
		WHERE archived = 0
		  AND (? OR id IN (SELECT value FROM json_each(?)))
		  AND (NOT :ephemeral OR ttl_sec > 0)
		  AND (:cutoff IS NULL OR (ttl_sec = 0 AND updated_at <= :cutoff))
		  AND EXISTS (SELECT 1 FROM jobs WHERE batch_id = batches.id)
		  AND NOT EXISTS (
			SELECT 1 FROM jobs WHERE batch_id = batches.id
			  AND (status NOT IN (?, ?, ?, ?)
			    OR (:ephemeral AND status IN ('failed','blocked'))
			    OR (:cutoff IS NOT NULL AND CASE WHEN finished_at > 0 THEN finished_at ELSE updated_at END > :cutoff))
		  )
		RETURNING id`, now, now, ids == nil, string(filter), sql.Named("ephemeral", ephemeral), sql.Named("cutoff", cutoff),
		model.JobStatusSucceeded, model.JobStatusFailed, model.JobStatusCancelled, model.JobStatusBlocked)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	archived := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		archived = append(archived, id)
	}
	return archived, rows.Err()
}

// RestoreBatch invalidates outstanding purge previews. Once file cleanup
// starts the batch can no longer safely be restored.
func (s *Store) RestoreBatch(ctx context.Context, id string) (*model.Batch, error) {
	b, err := scanBatch(s.db.QueryRowContext(ctx, `
		UPDATE batches SET archived = 0, archived_at = 0, expires_at = 0, ttl_sec = 0, archive_token = hex(randomblob(16)), updated_at = ?
		WHERE id = ? AND purge_pending = 0 RETURNING `+batchSelectCols, model.NowUnix(), id))
	if errors.Is(err, sql.ErrNoRows) {
		if _, err := s.GetBatch(ctx, id); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%w: batch is pending deletion", model.ErrConflict)
	}
	return b, err
}

func scanBatch(row scanner) (*model.Batch, error) {
	var b model.Batch
	var onFailure, notifyOn string
	var archived int
	err := row.Scan(
		&b.ID, &b.ProjectDir, &b.Priority, &onFailure, &notifyOn, &b.NotifierRef,
		&b.NotifyDebounceSec, &b.SummaryCursorAt, &archived, &b.CreatedAt, &b.UpdatedAt, &b.ArchivedAt, &b.ArchiveToken, &b.PurgePending, &b.PurgeError, &b.Paused, &b.TTLSec, &b.ExpiresAt,
	)
	if err != nil {
		return nil, err
	}
	b.OnFailure = model.BatchFailurePolicy(onFailure)
	b.NotifyOn = model.NotifyPolicy(notifyOn)
	b.Archived = archived != 0
	return &b, nil
}
