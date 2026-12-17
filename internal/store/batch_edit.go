package store

import (
	"context"
	"fmt"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// Only supplied settings are changed. A UI can also pin the values it saw
// when opening the dialog, without conflicting on unrelated runtime updates.
type BatchFields struct {
	TTLSec            *int64                    `json:"ttl_sec,omitempty"`
	ProjectDir        *string                   `json:"project_dir,omitempty"`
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
		(f.OnFailure == nil || *f.OnFailure == b.OnFailure) &&
		(f.NotifyOn == nil || *f.NotifyOn == b.NotifyOn) &&
		(f.NotifierRef == nil || *f.NotifierRef == b.NotifierRef) &&
		(f.NotifyDebounceSec == nil || *f.NotifyDebounceSec == b.NotifyDebounceSec)
}

// Retention uses updated_at as the restore time. Leave it, the jobs and
// completed notification receipts untouched.
func (s *Store) EditBatch(ctx context.Context, id string, edit BatchEdit) (*model.Batch, error) {
	if edit.BatchFields == (BatchFields{}) {
		return nil, fmt.Errorf("%w: no batch settings supplied", model.ErrInvalidInput)
	}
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
	if edit.Expected != nil && !edit.Expected.matches(batch) {
		return nil, fmt.Errorf("%w: batch settings changed, reload before editing", model.ErrConflict)
	}
	// Appending and ordinary configuration changes must never opt old data
	// into deletion. An existing batch can only opt out of its temporary TTL.
	if edit.TTLSec != nil && *edit.TTLSec != batch.TTLSec {
		if *edit.TTLSec != 0 {
			return nil, fmt.Errorf("%w: set ttl_sec on creation, use 0 to clear it", model.ErrInvalidInput)
		}
		// Invalidate a concurrent cleanup that read the previous deadline.
		if _, err := tx.ExecContext(ctx, `UPDATE batches SET ttl_sec=0, expires_at=0, archive_token=hex(randomblob(16)) WHERE id=?`, id); err != nil {
			return nil, err
		}
		batch.TTLSec, batch.ExpiresAt = 0, 0
	}
	oldRef, oldPolicy := batch.NotifierRef, batch.NotifyOn
	if edit.ProjectDir != nil {
		batch.ProjectDir, err = model.SourceDir(*edit.ProjectDir)
		if err != nil {
			return nil, err
		}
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
			return nil, err
		}
		batch.NotifierRef = name
		if target != "" {
			batch.NotifierRef += ":" + target
		}
	}
	if oldRef != batch.NotifierRef || oldPolicy != batch.NotifyOn {
		// A route change must not forward the old backlog, even after switching back.
		if _, err := tx.ExecContext(ctx, `UPDATE notification_logs SET status='skipped' WHERE batch_id=? AND status='pending'`, id); err != nil {
			return nil, err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE batches SET project_dir=?,on_failure=?,notifier_ref=?,notify_on=?,notify_debounce_sec=? WHERE id=?`,
		batch.ProjectDir, batch.OnFailure, batch.NotifierRef, batch.NotifyOn, batch.NotifyDebounceSec, id); err != nil {
		return nil, err
	}
	return batch, tx.Commit()
}
