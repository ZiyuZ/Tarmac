package store

import (
	"context"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// SetSilentCancel records notification suppression before requesting worker
// cancellation. Never apply it to a later execution or a completed job.
func (s *Store) SetSilentCancel(ctx context.Context, j *model.Job, silent bool) error {
	result, err := s.db.ExecContext(ctx, `UPDATE jobs SET silent_cancel = ?
        WHERE id = ? AND COALESCE(execution_id, '') = ? AND attempt = ?
        AND status IN ('queued','syncing','running','collecting')`, silent, j.ID, j.ExecutionID, j.Attempt)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return model.ErrNotFound
	}
	j.SilentCancel = silent
	return nil
}
