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
		n.Name, string(n.Kind), string(cfgStr), n.Enabled, n.CreatedAt, n.UpdatedAt,
	)
	return err
}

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

func (s *Store) DeleteNotifier(ctx context.Context, name string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM notifiers WHERE name = ?`, name)
	if err != nil {
		return err
	}
	if affected, err := res.RowsAffected(); err != nil {
		return err
	} else if affected == 0 {
		return fmt.Errorf("%w: notifier %s", model.ErrNotFound, name)
	}
	return nil
}

func scanNotifier(row scanner) (*model.Notifier, error) {
	var n model.Notifier
	var kind, cfgJSON string
	if err := row.Scan(&n.Name, &kind, &cfgJSON, &n.Enabled, &n.CreatedAt, &n.UpdatedAt); err != nil {
		return nil, err
	}
	n.Kind = model.NotifierKind(kind)
	if err := json.Unmarshal([]byte(cfgJSON), &n.Config); err != nil {
		return nil, fmt.Errorf("decode notifier %q: %w", n.Name, err)
	}
	return &n, nil
}

// --- Notification Logs & Receipts ---

type NotificationReceipt struct {
	JobID       string
	Attempt     int
	ExecutionID string
	Status      model.JobStatus
}

func (s *Store) InsertNotificationLog(ctx context.Context, l *model.NotificationLog, policy model.NotifyPolicy, receipts ...NotificationReceipt) error {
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
	if l.BatchID != "" && l.EventType != "test" {
		batch, err := getBatch(ctx, tx, l.BatchID)
		if errors.Is(err, model.ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		// A batch edit skips pending rows in its own transaction. Cover
		// the reverse ordering, where the edit committed before this insert.
		name, target := model.ParseNotifierRef(batch.NotifierRef)
		if l.Status == "pending" && (batch.PurgePending || batch.NotifyOn != policy || name != l.NotifierName || target != l.Target) {
			l.Status, l.NextRetryAt = "skipped", 0
		}
	}
	res, err := tx.ExecContext(ctx, `
		INSERT INTO notification_logs (batch_id, job_id, notifier_name, target, event_type, status, attempts, next_retry_at, payload, error, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		l.BatchID, l.JobID, l.NotifierName, l.Target, l.EventType, l.Status, l.Attempts, l.NextRetryAt, l.Payload, l.Error, l.CreatedAt,
	)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	for _, r := range receipts {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO notification_receipts (log_id, batch_id, job_id, attempt, execution_id, status)
			VALUES (?, ?, ?, ?, ?, ?)`,
			id, l.BatchID, r.JobID, r.Attempt, r.ExecutionID, string(r.Status),
		); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	l.ID = id
	return nil
}

func (s *Store) UnreportedJobs(ctx context.Context, batchID string) ([]*model.Job, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT j.id, j.name, j.status, j.attempt, j.execution_id, j.assigned_node, j.exit_code, j.failure_reason, j.failure_kind, j.finished_at, j.silent_cancel
		FROM jobs j
		WHERE j.batch_id = ? AND NOT EXISTS (
			SELECT 1 FROM notification_receipts r
			WHERE r.batch_id = j.batch_id AND r.job_id = j.id
			  AND r.attempt = j.attempt AND r.execution_id = j.execution_id AND r.status = j.status
		)
		ORDER BY j.created_at, j.id`, batchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []*model.Job
	for rows.Next() {
		j := &model.Job{BatchID: batchID}
		if err := rows.Scan(&j.ID, &j.Name, &j.Status, &j.Attempt, &j.ExecutionID, &j.AssignedNode, &j.ExitCode, &j.FailureReason, &j.FailureKind, &j.FinishedAt, &j.SilentCancel); err != nil {
			return nil, err
		}
		if !j.CancelAcknowledged() {
			jobs = append(jobs, j)
		}
	}
	return jobs, rows.Err()
}

func (s *Store) NextDueNotification(ctx context.Context, now int64) (*model.NotificationLog, error) {
	var l model.NotificationLog
	err := s.db.QueryRowContext(ctx, `
		SELECT id, notifier_name, attempts, payload FROM notification_logs
		WHERE status = 'pending' AND next_retry_at <= ?
		ORDER BY next_retry_at, id LIMIT 1`, now).Scan(&l.ID, &l.NotifierName, &l.Attempts, &l.Payload)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &l, err
}

func (s *Store) UpdateNotificationDelivery(ctx context.Context, id int64, status string, attempts int, nextRetryAt int64, detail string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE notification_logs SET status = ?, attempts = ?, next_retry_at = ?, error = ?
		WHERE id = ? AND status = 'pending'`, status, attempts, nextRetryAt, detail, id)
	return err
}

type NotificationFilter struct {
	BatchID  string
	Archived *bool
	BeforeID int64
	Limit    int
}

func (s *Store) ListNotificationLogs(ctx context.Context, filter NotificationFilter) ([]*model.NotificationLog, error) {
	query := `
		SELECT id, batch_id, job_id, notifier_name, target, event_type, status, attempts, next_retry_at, payload, error, created_at, archived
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
	return scanNotificationLogs(rows)
}

func scanNotificationLogs(rows *sql.Rows) ([]*model.NotificationLog, error) {
	var out []*model.NotificationLog
	for rows.Next() {
		var l model.NotificationLog
		if err := rows.Scan(&l.ID, &l.BatchID, &l.JobID, &l.NotifierName, &l.Target, &l.EventType, &l.Status, &l.Attempts, &l.NextRetryAt, &l.Payload, &l.Error, &l.CreatedAt, &l.Archived); err != nil {
			return nil, err
		}
		out = append(out, &l)
	}
	return out, rows.Err()
}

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
