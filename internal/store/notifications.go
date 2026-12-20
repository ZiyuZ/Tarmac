package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// --- Notifiers CRUD ---

// UpsertNotifier creates or updates a notifier preset.
func (s *Store) UpsertNotifier(ctx context.Context, n *model.Notifier) error {
	if n == nil || n.Name == "" || n.Kind == "" {
		return fmt.Errorf("%w: notifier name and kind are required", model.ErrInvalidInput)
	}
	now := model.NowUnix()
	if n.CreatedAt == 0 {
		n.CreatedAt = now
	}
	n.UpdatedAt = now

	cfgStr, err := json.Marshal(n.Config)
	if err != nil {
		return err
	}

	_, err = s.db.ExecContext(ctx, `
		INSERT INTO notifiers (name, kind, config_json, enabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET
			kind = excluded.kind,
			config_json = excluded.config_json,
			enabled = excluded.enabled,
			updated_at = excluded.updated_at`,
		n.Name, string(n.Kind), string(cfgStr), boolToInt(n.Enabled), n.CreatedAt, n.UpdatedAt,
	)
	return err
}

// GetNotifier fetches a notifier by name.
func (s *Store) GetNotifier(ctx context.Context, name string) (*model.Notifier, error) {
	return getNotifier(ctx, s.db, name)
}

func getNotifier(ctx context.Context, db querier, name string) (*model.Notifier, error) {
	row := db.QueryRowContext(ctx, `
		SELECT name, kind, config_json, enabled, created_at, updated_at
		FROM notifiers WHERE name = ?`, name)
	n, err := scanNotifier(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: notifier %s", model.ErrNotFound, name)
	}
	return n, err
}

// ListNotifiers returns all configured notifiers ordered by name ASC.
func (s *Store) ListNotifiers(ctx context.Context) ([]*model.Notifier, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT name, kind, config_json, enabled, created_at, updated_at
		FROM notifiers ORDER BY name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*model.Notifier
	for rows.Next() {
		n, err := scanNotifier(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// DeleteNotifier deletes a notifier by name.
func (s *Store) DeleteNotifier(ctx context.Context, name string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM notifiers WHERE name = ?`, name)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return fmt.Errorf("%w: notifier %s", model.ErrNotFound, name)
	}
	return nil
}

func scanNotifier(row scanner) (*model.Notifier, error) {
	var n model.Notifier
	var kind, cfgJSON string
	var enabled int
	if err := row.Scan(&n.Name, &kind, &cfgJSON, &enabled, &n.CreatedAt, &n.UpdatedAt); err != nil {
		return nil, err
	}
	n.Kind = model.NotifierKind(kind)
	n.Enabled = enabled != 0
	if err := json.Unmarshal([]byte(cfgJSON), &n.Config); err != nil {
		return nil, fmt.Errorf("decode notifier %q: %w", n.Name, err)
	}
	return &n, nil
}

// --- Notification Logs CRUD ---

// InsertNotificationLog records a notification delivery attempt.
func (s *Store) InsertNotificationLog(ctx context.Context, l *model.NotificationLog) error {
	if l == nil || l.EventType == "" || l.Status == "" {
		return fmt.Errorf("%w: event_type and status are required", model.ErrInvalidInput)
	}
	if l.CreatedAt == 0 {
		l.CreatedAt = model.NowUnix()
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// A notification can finish in flight after the archive was purged.
	// Keep test notifications independent of the batch namespace.
	if l.BatchID != "" && l.EventType != "test" {
		var present bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM batches WHERE id = ?)`, l.BatchID).Scan(&present); err != nil || !present {
			return err
		}
	}
	res, err := tx.ExecContext(ctx, `
		INSERT INTO notification_logs (batch_id, job_id, notifier_name, event_type, status, payload, error, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		l.BatchID, l.JobID, l.NotifierName, l.EventType, l.Status, l.Payload, l.Error, l.CreatedAt,
	)
	if err != nil {
		return err
	}
	// This timestamp is informational. Only the per-attempt receipts above
	// determine what to include in the next summary.
	if l.EventType == "batch_summary" && l.Status == "sent" {
		if _, err := tx.ExecContext(ctx, `UPDATE batches SET summary_cursor_at = ? WHERE id = ?`, l.CreatedAt, l.BatchID); err != nil {
			return err
		}
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	l.ID = id
	return nil
}

type NotificationFilter struct {
	PendingOnly bool
	BatchID     string
	Archived    *bool
	BeforeID    int64
	Limit       int
}

// ListNotificationLogs returns the newest receipts first. Leave Archived
// unset to audit all deliveries regardless of the dashboard's archive view.
func (s *Store) ListNotificationLogs(ctx context.Context, filter NotificationFilter) ([]*model.NotificationLog, error) {
	query := `
		SELECT id, batch_id, job_id, notifier_name, event_type, status, payload, error, created_at, archived
		FROM notification_logs WHERE 1=1`
	var args []any
	if filter.BatchID != "" {
		query += " AND batch_id = ?"
		args = append(args, filter.BatchID)
	}
	if filter.Archived != nil {
		query += " AND archived = ?"
		args = append(args, *filter.Archived)
	}
	if filter.PendingOnly {
		query += " AND status = 'pending'"
	}
	if filter.BeforeID > 0 {
		query += " AND id < ?"
		args = append(args, filter.BeforeID)
	}
	query += " ORDER BY id DESC"
	if filter.Limit > 0 {
		query += " LIMIT ?"
		args = append(args, filter.Limit)
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*model.NotificationLog
	for rows.Next() {
		var l model.NotificationLog
		if err := rows.Scan(&l.ID, &l.BatchID, &l.JobID, &l.NotifierName, &l.EventType, &l.Status, &l.Payload, &l.Error, &l.CreatedAt, &l.Archived); err != nil {
			return nil, err
		}
		out = append(out, &l)
	}
	return out, rows.Err()
}

// SetNotificationsArchived only changes visibility. A receipt remains
// still covers the same execution after archival.
func (s *Store) SetNotificationsArchived(ctx context.Context, ids []int64, archived bool) (int64, error) {
	if len(ids) == 0 {
		return 0, fmt.Errorf("%w: ids must not be empty", model.ErrInvalidInput)
	}
	for _, id := range ids {
		if id <= 0 {
			return 0, fmt.Errorf("%w: notification ids must be positive", model.ErrInvalidInput)
		}
	}
	data, err := json.Marshal(ids)
	if err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE notification_logs SET archived = ?
		WHERE id IN (SELECT value FROM json_each(?)) AND archived <> ?`, archived, string(data), archived)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
