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

const batchSelectCols = `id, project_dir, priority, on_failure, notify_on, notifier_ref,
	notify_debounce_sec, archived, created_at, updated_at, archived_at, purge_pending, purge_error, paused, ttl_sec, expires_at`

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
			notify_debounce_sec, archived, created_at, updated_at, paused, ttl_sec, archived_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, CASE WHEN ? THEN ? ELSE 0 END)`
	if ifMissing {
		query += " ON CONFLICT(id) DO NOTHING"
	}
	_, err := db.ExecContext(ctx, query,
		b.ID, b.ProjectDir, b.Priority, string(b.OnFailure), string(b.NotifyOn), b.NotifierRef,
		b.NotifyDebounceSec, b.Archived, b.CreatedAt, b.UpdatedAt, b.Paused, b.TTLSec, b.Archived, now,
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return fmt.Errorf("%w: batch %s", model.ErrAlreadyExists, b.ID)
		}
		return err
	}
	return nil
}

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

func (s *Store) ListBatches(ctx context.Context, archived *bool) ([]*model.Batch, error) {
	query := `SELECT ` + batchSelectCols + ` FROM batches`
	var args []any
	if archived != nil {
		query += ` WHERE archived = ?`
		args = append(args, *archived)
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

func (s *Store) ArchiveCompletedBatches(ctx context.Context, ids []string, cutoff *int64) ([]string, error) {
	return s.archiveCompleted(ctx, ids, cutoff, false)
}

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
		UPDATE batches SET archived = 1, archived_at = ?, updated_at = ?,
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

func (s *Store) RestoreBatch(ctx context.Context, id string) (*model.Batch, error) {
	b, err := scanBatch(s.db.QueryRowContext(ctx, `
		UPDATE batches SET archived = 0, archived_at = 0, expires_at = 0, ttl_sec = 0, updated_at = ?
		WHERE id = ? AND purge_pending = 0 RETURNING `+batchSelectCols, model.NowUnix(), id))
	if errors.Is(err, sql.ErrNoRows) {
		if _, err := s.GetBatch(ctx, id); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%w: batch is pending deletion", model.ErrConflict)
	}
	return b, err
}

type BatchFields struct {
	TTLSec            *int64                    `json:"ttl_sec,omitempty"`
	ProjectDir        *string                   `json:"project_dir,omitempty"`
	Priority          *int                      `json:"priority,omitempty"`
	OnFailure         *model.BatchFailurePolicy `json:"on_failure,omitempty"`
	NotifyOn          *model.NotifyPolicy       `json:"notify_on,omitempty"`
	NotifierRef       *string                   `json:"notifier_ref,omitempty"`
	NotifyDebounceSec *int                      `json:"notify_debounce_sec,omitempty"`
}

type BatchEdit struct {
	BatchFields
	Expected *BatchFields `json:"expected,omitempty"`
}

func (f BatchFields) matches(b *model.Batch) bool {
	return (f.TTLSec == nil || *f.TTLSec == b.TTLSec) &&
		(f.ProjectDir == nil || *f.ProjectDir == b.ProjectDir) &&
		(f.Priority == nil || *f.Priority == b.Priority) &&
		(f.OnFailure == nil || *f.OnFailure == b.OnFailure) &&
		(f.NotifyOn == nil || *f.NotifyOn == b.NotifyOn) &&
		(f.NotifierRef == nil || *f.NotifierRef == b.NotifierRef) &&
		(f.NotifyDebounceSec == nil || *f.NotifyDebounceSec == b.NotifyDebounceSec)
}

func (s *Store) EditBatch(ctx context.Context, id string, edit BatchEdit) (*model.Batch, map[string]int, error) {
	if edit.BatchFields == (BatchFields{}) {
		return nil, nil, fmt.Errorf("%w: no batch settings supplied", model.ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	batch, err := getBatch(ctx, tx, id)
	if err != nil {
		return nil, nil, err
	}
	if batch.PurgePending {
		return nil, nil, fmt.Errorf("%w: batch is pending deletion", model.ErrConflict)
	}
	if edit.Expected != nil && !edit.Expected.matches(batch) {
		return nil, nil, fmt.Errorf("%w: batch settings changed, reload before editing", model.ErrConflict)
	}
	if edit.TTLSec != nil && *edit.TTLSec != batch.TTLSec {
		if *edit.TTLSec != 0 {
			return nil, nil, fmt.Errorf("%w: set ttl_sec on creation, use 0 to clear it", model.ErrInvalidInput)
		}
		if _, err := tx.ExecContext(ctx, `UPDATE batches SET ttl_sec=0, expires_at=0 WHERE id=?`, id); err != nil {
			return nil, nil, err
		}
		batch.TTLSec, batch.ExpiresAt = 0, 0
	}
	oldRef, oldPolicy := batch.NotifierRef, batch.NotifyOn
	if edit.ProjectDir != nil {
		batch.ProjectDir, err = model.SourceDir(*edit.ProjectDir)
		if err != nil {
			return nil, nil, err
		}
	}
	if edit.Priority != nil {
		batch.Priority = *edit.Priority
	}
	if edit.OnFailure != nil {
		batch.OnFailure = *edit.OnFailure
	}
	if edit.NotifyDebounceSec != nil {
		batch.NotifyDebounceSec = *edit.NotifyDebounceSec
		if batch.NotifyDebounceSec == 0 {
			batch.NotifyDebounceSec = 30
		}
	}
	if edit.NotifyOn != nil {
		batch.NotifyOn = *edit.NotifyOn
	}
	if edit.NotifierRef != nil {
		batch.NotifierRef = *edit.NotifierRef
	}
	if batch.NotifierRef != "" && (edit.NotifierRef != nil || (oldPolicy != batch.NotifyOn && batch.NotifyOn != model.NotifyNone)) {
		name, target := model.ParseNotifierRef(batch.NotifierRef)
		if err := validateDestination(ctx, tx, name, target); err != nil {
			return nil, nil, err
		}
		batch.NotifierRef = name
		if target != "" {
			batch.NotifierRef += ":" + target
		}
	}
	if oldRef != batch.NotifierRef || oldPolicy != batch.NotifyOn {
		if _, err := tx.ExecContext(ctx, `UPDATE notification_logs SET status='skipped' WHERE batch_id=? AND status='pending'`, id); err != nil {
			return nil, nil, err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE batches SET project_dir=?,priority=?,on_failure=?,notifier_ref=?,notify_on=?,notify_debounce_sec=? WHERE id=?`,
		batch.ProjectDir, batch.Priority, batch.OnFailure, batch.NotifierRef, batch.NotifyOn, batch.NotifyDebounceSec, id); err != nil {
		return nil, nil, err
	}
	var priorityChanges map[string]int
	if edit.Priority != nil {
		rows, err := tx.QueryContext(ctx, `UPDATE jobs SET priority=?, updated_at=?
			WHERE batch_id=? AND status='queued' AND execution_id='' AND priority<>?
			RETURNING id`, batch.Priority, model.NowUnix(), id, batch.Priority)
		if err != nil {
			return nil, nil, err
		}
		priorityChanges = make(map[string]int)
		for rows.Next() {
			var jobID string
			if err := rows.Scan(&jobID); err != nil {
				rows.Close()
				return nil, nil, err
			}
			priorityChanges[jobID] = batch.Priority
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, nil, err
		}
		rows.Close()
	}
	return batch, priorityChanges, tx.Commit()
}

func scanBatch(row scanner) (*model.Batch, error) {
	var b model.Batch
	var onFailure, notifyOn string
	err := row.Scan(
		&b.ID, &b.ProjectDir, &b.Priority, &onFailure, &notifyOn, &b.NotifierRef,
		&b.NotifyDebounceSec, &b.Archived, &b.CreatedAt, &b.UpdatedAt, &b.ArchivedAt, &b.PurgePending, &b.PurgeError, &b.Paused, &b.TTLSec, &b.ExpiresAt,
	)
	if err != nil {
		return nil, err
	}
	b.OnFailure = model.BatchFailurePolicy(onFailure)
	b.NotifyOn = model.NotifyPolicy(notifyOn)
	return &b, nil
}
