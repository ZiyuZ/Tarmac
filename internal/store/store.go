package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	_ "modernc.org/sqlite"
)

// Store wraps a pure-Go SQLite database for Tarmac state persistence.
type Store struct {
	db *sql.DB
}

// Open opens (or creates) a SQLite database at dbPath, enables WAL mode,
// foreign keys, busy_timeout=5000, and applies the schema.
func Open(dbPath string) (*Store, error) {
	if dbPath == "" {
		return nil, fmt.Errorf("%w: dbPath is required", model.ErrInvalidInput)
	}

	dsn := dbPath
	if strings.Contains(dsn, "?") {
		dsn += "&"
	} else {
		dsn += "?"
	}
	dsn += "_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)"

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	// SQLite handles concurrent writers best with a single connection in Go's pool.
	db.SetMaxOpenConns(1)

	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}

	pragmas := []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA foreign_keys=ON;",
		"PRAGMA busy_timeout=5000;",
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("exec %s: %w", p, err)
		}
	}

	if err := initOrValidateSchema(db, dbPath); err != nil {
		_ = db.Close()
		return nil, err
	}

	return &Store{db: db}, nil
}

const currentSchemaVersion = 19

var requiredSchemaColumns = map[string][]string{
	"external_resources": {"node_id", "project", "name", "path", "token"},
	"nodes":              {"id", "kind", "auto_connect", "resource_root", "worker_url", "cpu_percent", "mem_used_mb", "disk_free_gb", "os_info", "hostname"},
	"batches":            {"id", "priority", "on_failure", "notify_on", "summary_cursor_at", "archived_at", "archive_token", "purge_pending", "purge_error", "paused", "ttl_sec", "expires_at"},
	"jobs":               {"storage_id", "id", "batch_id", "name", "sync_summary_json", "status", "clean_workspace", "workspace_cleaned", "inject_python", "attempt", "execution_id", "silent_cancel", "config_revision", "retry_base", "max_retries"},
	"job_attempts":       {"storage_id", "job_id", "output_dir", "output_removed", "attempt", "execution_id", "status", "assigned_node", "exit_code", "failure_reason", "started_at", "finished_at", "config_revision"},
	"job_revisions":      {"job_id", "revision", "changed_at", "config_json"},
	"job_deps":           {"job_id", "depends_on_job_id"},
	"job_metrics":        {"id", "job_id", "execution_id", "report_index", "phase", "message", "metrics_json", "config_json", "conclusion"},
	"notifiers":          {"name", "kind", "config_json"},
	"notification_logs":  {"id", "batch_id", "notifier_name", "status", "archived"},
	"node_usage":         {"id", "node_id", "cpu_percent", "vram_used_mb"},
	"settings":           {"key", "value"},
	"storage_snapshots":  {"node_id", "scanned_at", "stale", "snapshot_json"},
}

func initOrValidateSchema(db *sql.DB, dsn string) error {
	dbLoc := displayDBPath(dsn)
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("begin schema check for %s: %w", dbLoc, err)
	}
	defer tx.Rollback()

	var version int
	if err := tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("read schema version for %s: %w", dbLoc, err)
	}
	switch version {
	case 0:
		var tables int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'`).Scan(&tables); err != nil {
			return fmt.Errorf("inspect database %s: %w", dbLoc, err)
		}
		if tables != 0 {
			return fmt.Errorf("incompatible database schema at %s (unversioned): please remove or rename this file and restart tarmac server", dbLoc)
		}
		if _, err := tx.Exec(schemaSQL + purgeSchema + storageSchema + nodeConnectionSchema + batchPauseSchema + resourceSchema + externalResourceSchema + jobRevisionSchema + retrySchema + workspaceSchema + batchRetentionSchema + batchPrioritySchema + storageSnapshotsSchema); err != nil {
			return fmt.Errorf("init schema: %w", err)
		}
	case 1:
		if err := migrateV1(tx); err != nil {
			return fmt.Errorf("upgrade schema in %s: %w", dbLoc, err)
		}
		fallthrough
	case 2:
		if _, err := tx.Exec(`ALTER TABLE job_metrics ADD COLUMN config_json TEXT NOT NULL DEFAULT '';
			ALTER TABLE job_metrics ADD COLUMN conclusion TEXT NOT NULL DEFAULT '';`); err != nil {
			return fmt.Errorf("upgrade job reports in %s: %w", dbLoc, err)
		}
		fallthrough
	case 3:
		if _, err := tx.Exec(`ALTER TABLE notification_logs ADD COLUMN archived INTEGER NOT NULL DEFAULT 0;` + notificationArchiveIndex); err != nil {
			return fmt.Errorf("upgrade notification history in %s: %w", dbLoc, err)
		}
		fallthrough
	case 4:
		// Only the last execution still present in jobs has a known outcome.
		if _, err := tx.Exec(`ALTER TABLE jobs ADD COLUMN silent_cancel INTEGER NOT NULL DEFAULT 0;` + jobAttemptsSchema +
			`INSERT INTO job_attempts (job_id, ` + attemptColumns + `)
			SELECT id, ` + attemptColumns + ` FROM jobs
			WHERE attempt > 0 AND execution_id <> ''
			  AND status IN ('succeeded', 'failed', 'cancelled', 'blocked');`); err != nil {
			return fmt.Errorf("upgrade job attempts in %s: %w", dbLoc, err)
		}
		fallthrough
	case 5:
		// Preserve the active family. The retired sage and sand light
		// palettes use the user's previous dark choice when available.
		if _, err := tx.Exec(`UPDATE settings SET value = json_set(
			json_remove(value, '$.lightPalette', '$.darkPalette'), '$.palette',
			CASE
				WHEN coalesce(value ->> '$.theme', 'light') = 'light'
					AND coalesce(value ->> '$.lightPalette', 'paper') = 'paper' THEN 'default'
				WHEN value ->> '$.darkPalette' = 'tokyo-night' THEN 'tokyo'
				WHEN value ->> '$.darkPalette' = 'one-dark' THEN 'one'
				ELSE 'default'
			END)
			WHERE key = 'ui' AND json_valid(value)`); err != nil {
			return fmt.Errorf("upgrade UI palette in %s: %w", dbLoc, err)
		}
		fallthrough
	case 6:
		if _, err := tx.Exec(purgeSchema); err != nil {
			return fmt.Errorf("upgrade archive metadata in %s: %w", dbLoc, err)
		}
		fallthrough
	case 7:
		if _, err := tx.Exec("ALTER TABLE jobs ADD COLUMN inject_python INTEGER NOT NULL DEFAULT 0"); err != nil {
			return fmt.Errorf("upgrade job SDK setting in %s: %w", dbLoc, err)
		}
		fallthrough
	case 8:
		if _, err := tx.Exec(storageSchema); err != nil {
			return fmt.Errorf("upgrade output storage in %s: %w", dbLoc, err)
		}
		fallthrough
	case 9:
		if _, err := tx.Exec(nodeConnectionSchema); err != nil {
			return fmt.Errorf("upgrade node connection preferences in %s: %w", dbLoc, err)
		}
		fallthrough
	case 10:
		if _, err := tx.Exec(batchPauseSchema); err != nil {
			return fmt.Errorf("upgrade batch scheduling in %s: %w", dbLoc, err)
		}
		fallthrough
	case 11:
		if _, err := tx.Exec(resourceSchema); err != nil {
			return fmt.Errorf("upgrade node resource directories in %s: %w", dbLoc, err)
		}
		fallthrough
	case 12:
		if _, err := tx.Exec(externalResourceSchema); err != nil {
			return fmt.Errorf("upgrade external resources in %s: %w", dbLoc, err)
		}
		fallthrough
	case 13:
		if _, err := tx.Exec(jobRevisionSchema); err != nil {
			return fmt.Errorf("upgrade job revisions in %s: %w", dbLoc, err)
		}
		fallthrough
	case 14:
		if _, err := tx.Exec(retrySchema); err != nil {
			return fmt.Errorf("upgrade job retries in %s: %w", dbLoc, err)
		}
		fallthrough
	case 15:
		if _, err := tx.Exec(workspaceSchema); err != nil {
			return fmt.Errorf("upgrade job workspaces in %s: %w", dbLoc, err)
		}
		fallthrough
	case 16:
		if _, err := tx.Exec(batchRetentionSchema); err != nil {
			return fmt.Errorf("upgrade batch retention in %s: %w", dbLoc, err)
		}
		fallthrough
	case 17:
		if _, err := tx.Exec(batchPrioritySchema); err != nil {
			return fmt.Errorf("upgrade batch priority in %s: %w", dbLoc, err)
		}
		fallthrough
	case 18:
		if _, err := tx.Exec(storageSnapshotsSchema); err != nil {
			return fmt.Errorf("upgrade storage snapshots in %s: %w", dbLoc, err)
		}
	case currentSchemaVersion:
	default:
		return fmt.Errorf("incompatible database schema at %s (found version %d, expected %d)", dbLoc, version, currentSchemaVersion)
	}

	if err := validateSchema(tx); err != nil {
		return fmt.Errorf("incompatible database schema at %s: %w", dbLoc, err)
	}
	if _, err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_notifications_pending ON notification_logs(notifier_name, id) WHERE status = 'pending'`); err != nil {
		return fmt.Errorf("index pending notifications: %w", err)
	}
	if version != currentSchemaVersion {
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", currentSchemaVersion)); err != nil {
			return fmt.Errorf("set schema version: %w", err)
		}
	}
	return tx.Commit()
}

func validateSchema(tx *sql.Tx) error {
	for table, wantCols := range requiredSchemaColumns {
		rows, err := tx.Query("SELECT name FROM pragma_table_info(?)", table)
		if err != nil {
			return err
		}
		haveCols := make(map[string]bool)
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				rows.Close()
				return err
			}
			haveCols[name] = true
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, col := range wantCols {
			if !haveCols[col] {
				return fmt.Errorf("missing %s.%s", table, col)
			}
		}
	}
	return nil
}

func migrateV1(tx *sql.Tx) error {
	// Some builds added columns without changing user_version.
	for _, col := range []struct{ table, name, definition string }{
		{"nodes", "worker_url", "TEXT DEFAULT ''"},
		{"jobs", "clean_workspace", "INTEGER DEFAULT 0"},
		{"job_metrics", "execution_id", "TEXT"},
		{"job_metrics", "report_index", "INTEGER"},
	} {
		var exists bool
		if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info(?) WHERE name = ?)", col.table, col.name).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			if _, err := tx.Exec("ALTER TABLE " + col.table + " ADD COLUMN " + col.name + " " + col.definition); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(metricSourceIndex); err != nil {
		return err
	}

	// Remove the retired fixed-memory policy without interpreting its value.
	if _, err := tx.Exec("DELETE FROM settings WHERE key = 'external_gpu_busy_mb'"); err != nil {
		return err
	}

	// Only a finished single attempt has unambiguous ownership. A worker
	// replay may already have supplied tagged copies, so leave any mixed
	// history intact. Take the candidate set before tagging the first row.
	_, err := tx.Exec(`WITH attributable AS MATERIALIZED (
		SELECT j.id, j.execution_id FROM jobs j
		WHERE j.attempt = 1 AND TRIM(j.execution_id) <> ''
		AND j.status IN ('succeeded', 'failed', 'cancelled', 'blocked')
		AND NOT EXISTS (
			SELECT 1 FROM job_metrics tagged
			WHERE tagged.job_id = j.id AND tagged.execution_id <> ''
		)
	)
	UPDATE job_metrics AS m SET execution_id = a.execution_id
	FROM attributable AS a
	WHERE m.job_id = a.id AND (m.execution_id IS NULL OR m.execution_id = '')`)
	return err
}

func displayDBPath(dsn string) string {
	if dsn == ":memory:" || strings.HasPrefix(dsn, "file:") {
		return dsn
	}
	if abs, err := filepath.Abs(dsn); err == nil {
		return abs
	}
	return dsn
}

// Close closes the underlying SQLite database.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// DB returns the underlying *sql.DB for advanced queries or testing.
func (s *Store) DB() *sql.DB {
	return s.db
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func marshalJSONOrDefault(v any, def string) (string, error) {
	if v == nil {
		return def, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	if string(b) == "null" {
		return def, nil
	}
	return string(b), nil
}

func isUniqueConstraintErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed") || strings.Contains(msg, "PRIMARY KEY constraint failed")
}

// --- Nodes CRUD ---

// CreateNode inserts a new node.
func (s *Store) CreateNode(ctx context.Context, n *model.Node) error {
	if n == nil || n.ID == "" || n.Kind == "" {
		return fmt.Errorf("%w: node id and kind are required", model.ErrInvalidInput)
	}
	now := model.NowUnix()
	if n.CreatedAt == 0 {
		n.CreatedAt = now
	}
	if n.UpdatedAt == 0 {
		n.UpdatedAt = now
	}
	if n.SSHPort == 0 {
		n.SSHPort = 22
	}
	if n.AuthMode == "" {
		n.AuthMode = model.AuthModeKey
	}
	if n.NvidiaSMI == "" {
		n.NvidiaSMI = "nvidia-smi"
	}
	if n.Status == "" {
		n.Status = model.NodeStatusOffline
	}

	tagsJSON, err := marshalJSONOrDefault(n.Tags, "[]")
	if err != nil {
		return err
	}
	envJSON, err := marshalJSONOrDefault(n.Env, "{}")
	if err != nil {
		return err
	}
	gpuJSON, err := marshalJSONOrDefault(n.GPUSnapshot, "[]")
	if err != nil {
		return err
	}

	_, err = s.db.ExecContext(ctx, `
		INSERT INTO nodes (
			id, kind, worker_url, ssh_host, ssh_user, ssh_port, auth_mode, password_enc,
			work_root, resource_root, data_dir, nvidia_smi, priority, is_default, enabled, paused, auto_connect,
			tags_json, env_json, token, worker_port, status, last_error, last_seen_at,
			gpu_snapshot_json, cpu_percent, mem_used_mb, mem_total_mb, disk_free_gb, disk_total_gb, os_info, hostname, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		n.ID, string(n.Kind), n.WorkerURL, n.SSHHost, n.SSHUser, n.SSHPort, string(n.AuthMode), n.PasswordEnc,
		n.WorkRoot, n.ResourceRoot, n.DataDir, n.NvidiaSMI, n.Priority, boolToInt(n.IsDefault), boolToInt(n.Enabled), boolToInt(n.Paused), n.AutoConnect,
		tagsJSON, envJSON, n.Token, n.WorkerPort, string(n.Status), n.LastError, n.LastSeenAt,
		gpuJSON, n.CPUPercent, n.MemUsedMB, n.MemTotalMB, n.DiskFreeGB, n.DiskTotalGB, n.OSInfo, n.Hostname, n.CreatedAt, n.UpdatedAt,
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return fmt.Errorf("%w: node %s", model.ErrAlreadyExists, n.ID)
		}
		return err
	}
	return nil
}

// GetNode fetches a node by ID.
func (s *Store) GetNode(ctx context.Context, id string) (*model.Node, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, kind, worker_url, ssh_host, ssh_user, ssh_port, auth_mode, password_enc,
			work_root, resource_root, data_dir, nvidia_smi, priority, is_default, enabled, paused, auto_connect,
			tags_json, env_json, token, worker_port, status, last_error, last_seen_at,
			gpu_snapshot_json, cpu_percent, mem_used_mb, mem_total_mb, disk_free_gb, disk_total_gb, os_info, hostname, created_at, updated_at
		FROM nodes WHERE id = ?`, id)
	n, err := scanNode(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: node %s", model.ErrNotFound, id)
	}
	return n, err
}

// ListNodes returns all nodes ordered by priority DESC, id ASC.
func (s *Store) ListNodes(ctx context.Context) ([]*model.Node, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, kind, worker_url, ssh_host, ssh_user, ssh_port, auth_mode, password_enc,
			work_root, resource_root, data_dir, nvidia_smi, priority, is_default, enabled, paused, auto_connect,
			tags_json, env_json, token, worker_port, status, last_error, last_seen_at,
			gpu_snapshot_json, cpu_percent, mem_used_mb, mem_total_mb, disk_free_gb, disk_total_gb, os_info, hostname, created_at, updated_at
		FROM nodes ORDER BY priority DESC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var nodes []*model.Node
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, n)
	}
	return nodes, rows.Err()
}

// UpdateNode updates an existing node.
func (s *Store) UpdateNode(ctx context.Context, n *model.Node) error {
	if n == nil || n.ID == "" {
		return fmt.Errorf("%w: node id is required", model.ErrInvalidInput)
	}
	n.UpdatedAt = model.NowUnix()
	tagsJSON, err := marshalJSONOrDefault(n.Tags, "[]")
	if err != nil {
		return err
	}
	envJSON, err := marshalJSONOrDefault(n.Env, "{}")
	if err != nil {
		return err
	}
	gpuJSON, err := marshalJSONOrDefault(n.GPUSnapshot, "[]")
	if err != nil {
		return err
	}

	res, err := s.db.ExecContext(ctx, `
		UPDATE nodes SET
			kind = ?, worker_url = ?, ssh_host = ?, ssh_user = ?, ssh_port = ?, auth_mode = ?, password_enc = ?,
			work_root = ?, resource_root = ?, data_dir = ?, nvidia_smi = ?, priority = ?, is_default = ?, enabled = ?, paused = ?, auto_connect = ?,
			tags_json = ?, env_json = ?, token = ?, worker_port = ?, status = ?, last_error = ?, last_seen_at = ?,
			gpu_snapshot_json = ?, cpu_percent = ?, mem_used_mb = ?, mem_total_mb = ?, disk_free_gb = ?, disk_total_gb = ?, os_info = ?, hostname = ?, updated_at = ?
		WHERE id = ?`,
		string(n.Kind), n.WorkerURL, n.SSHHost, n.SSHUser, n.SSHPort, string(n.AuthMode), n.PasswordEnc,
		n.WorkRoot, n.ResourceRoot, n.DataDir, n.NvidiaSMI, n.Priority, boolToInt(n.IsDefault), boolToInt(n.Enabled), boolToInt(n.Paused), n.AutoConnect,
		tagsJSON, envJSON, n.Token, n.WorkerPort, string(n.Status), n.LastError, n.LastSeenAt,
		gpuJSON, n.CPUPercent, n.MemUsedMB, n.MemTotalMB, n.DiskFreeGB, n.DiskTotalGB, n.OSInfo, n.Hostname, n.UpdatedAt, n.ID,
	)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return fmt.Errorf("%w: node %s", model.ErrNotFound, n.ID)
	}
	return nil
}

// UpdateNodeTelemetry updates only runtime status/telemetry columns for a node,
// avoiding clobbering concurrent user config changes (paused, is_default, enabled, etc.).
func (s *Store) UpdateNodeTelemetry(ctx context.Context, n *model.Node) error {
	if n == nil || n.ID == "" {
		return fmt.Errorf("%w: node id is required", model.ErrInvalidInput)
	}
	n.UpdatedAt = model.NowUnix()
	gpuJSON, err := marshalJSONOrDefault(n.GPUSnapshot, "[]")
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE nodes SET
			status = ?, last_error = ?, last_seen_at = ?,
			gpu_snapshot_json = ?, cpu_percent = ?, mem_used_mb = ?, mem_total_mb = ?,
			disk_free_gb = ?, disk_total_gb = ?, os_info = ?, hostname = ?, updated_at = ?
		WHERE id = ?`,
		string(n.Status), n.LastError, n.LastSeenAt,
		gpuJSON, n.CPUPercent, n.MemUsedMB, n.MemTotalMB,
		n.DiskFreeGB, n.DiskTotalGB, n.OSInfo, n.Hostname, n.UpdatedAt, n.ID,
	)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return fmt.Errorf("%w: node %s", model.ErrNotFound, n.ID)
	}
	return nil
}

// DeleteNode deletes a node by ID.
func (s *Store) DeleteNode(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM nodes WHERE id = ?`, id)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return fmt.Errorf("%w: node %s", model.ErrNotFound, id)
	}
	return nil
}

// SetDefaultNode marks id as the sole default node in a transaction.
func (s *Store) SetDefaultNode(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `UPDATE nodes SET is_default = 0`); err != nil {
		return err
	}
	now := model.NowUnix()
	res, err := tx.ExecContext(ctx, `UPDATE nodes SET is_default = 1, updated_at = ? WHERE id = ?`, now, id)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return fmt.Errorf("%w: node %s", model.ErrNotFound, id)
	}
	return tx.Commit()
}

type scanner interface {
	Scan(dest ...any) error
}

func scanNode(row scanner) (*model.Node, error) {
	var n model.Node
	var kind, authMode, status string
	var isDefault, enabled, paused int
	var tagsJSON, envJSON, gpuJSON string

	err := row.Scan(
		&n.ID, &kind, &n.WorkerURL, &n.SSHHost, &n.SSHUser, &n.SSHPort, &authMode, &n.PasswordEnc,
		&n.WorkRoot, &n.ResourceRoot, &n.DataDir, &n.NvidiaSMI, &n.Priority, &isDefault, &enabled, &paused, &n.AutoConnect,
		&tagsJSON, &envJSON, &n.Token, &n.WorkerPort, &status, &n.LastError, &n.LastSeenAt,
		&gpuJSON, &n.CPUPercent, &n.MemUsedMB, &n.MemTotalMB, &n.DiskFreeGB, &n.DiskTotalGB, &n.OSInfo, &n.Hostname, &n.CreatedAt, &n.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	n.Kind = model.NodeKind(kind)
	n.AuthMode = model.AuthMode(authMode)
	n.Status = model.NodeStatus(status)
	n.IsDefault = isDefault != 0
	n.Enabled = enabled != 0
	n.Paused = paused != 0

	if err := json.Unmarshal([]byte(tagsJSON), &n.Tags); err != nil {
		n.Tags = []string{}
	}
	if err := json.Unmarshal([]byte(envJSON), &n.Env); err != nil {
		n.Env = map[string]string{}
	}
	if err := json.Unmarshal([]byte(gpuJSON), &n.GPUSnapshot); err != nil {
		n.GPUSnapshot = []model.GPUInfo{}
	}
	return &n, nil
}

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

// --- Jobs CRUD ---

// JobFilter specifies optional filters for ListJobs.
type JobFilter struct {
	BatchID string
	Status  model.JobStatus
}

// CreateJob inserts a new job.
func (s *Store) CreateJob(ctx context.Context, j *model.Job) error {
	return s.persistJob(ctx, j, insertJob)
}

func insertJob(ctx context.Context, db executor, j *model.Job) error {
	if j == nil || j.ID == "" || j.BatchID == "" || j.Name == "" {
		return fmt.Errorf("%w: job id, batch_id and name are required", model.ErrInvalidInput)
	}
	if err := j.Config().Validate(); err != nil {
		return fmt.Errorf("job %q: %w", j.Name, err)
	}
	now := model.NowUnix()
	j.ConfigRevision = 1
	if j.CreatedAt == 0 {
		j.CreatedAt = now
	}
	if j.UpdatedAt == 0 {
		j.UpdatedAt = now
	}
	if j.NodeReq == "" {
		j.NodeReq = "auto"
	}
	if j.Status == "" {
		j.Status = model.JobStatusQueued
	}

	cmdJSON, err := marshalJSONOrDefault(j.Command, "[]")
	if err != nil {
		return err
	}
	reqTagsJSON, err := marshalJSONOrDefault(j.RequireTags, "[]")
	if err != nil {
		return err
	}
	envJSON, err := marshalJSONOrDefault(j.Env, "{}")
	if err != nil {
		return err
	}
	assignedGPUsJSON, err := marshalJSONOrDefault(j.AssignedGPUs, "[]")
	if err != nil {
		return err
	}
	artifactsJSON, err := marshalJSONOrDefault(j.Artifacts, "[]")
	if err != nil {
		return err
	}
	progressJSON, err := marshalJSONOrDefault(j.Progress, "{}")
	if err != nil {
		return err
	}
	syncSummaryJSON, err := marshalJSONOrDefault(j.SyncSummary, "")
	if err != nil {
		return err
	}

	var exitCode sql.NullInt64
	if j.ExitCode != nil {
		exitCode = sql.NullInt64{Int64: int64(*j.ExitCode), Valid: true}
	}

	_, err = db.ExecContext(ctx, `
		INSERT INTO jobs (
			id, batch_id, name, command_json, work_dir, clean_workspace, inject_python, node_req, require_tags_json,
			gpus, min_vram_mb, min_disk_gb, collect_glob, env_json, priority, status,
			assigned_node, assigned_gpus_json, execution_id, attempt, max_retries,
			exit_code, failure_reason, git_commit, git_dirty, sync_summary_json,
			storage_id, output_dir, artifacts_json, progress_json,
			started_at, finished_at, created_at, updated_at, config_revision, retry_base, workspace_cleaned
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		j.ID, j.BatchID, j.Name, cmdJSON, j.WorkDir, boolToInt(j.CleanWorkspace), j.InjectPython, j.NodeReq, reqTagsJSON,
		j.GPUs, j.MinVRAMMB, j.MinDiskGB, j.CollectGlob, envJSON, j.Priority, string(j.Status),
		j.AssignedNode, assignedGPUsJSON, j.ExecutionID, j.Attempt, j.MaxRetries,
		exitCode, j.FailureReason, j.GitCommit, boolToInt(j.GitDirty), syncSummaryJSON,
		j.StorageID, j.OutputDir, artifactsJSON, progressJSON,
		j.StartedAt, j.FinishedAt, j.CreatedAt, j.UpdatedAt, j.ConfigRevision, j.RetryBase, j.WorkspaceCleaned,
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return fmt.Errorf("%w: job %s (batch=%s name=%s)", model.ErrAlreadyExists, j.ID, j.BatchID, j.Name)
		}
		return err
	}
	return nil
}

const jobSelectCols = `
	id, batch_id, name, command_json, work_dir, clean_workspace, inject_python, node_req, require_tags_json,
	gpus, min_vram_mb, min_disk_gb, collect_glob, env_json, priority, status,
	assigned_node, assigned_gpus_json, execution_id, attempt, max_retries,
	exit_code, failure_reason, git_commit, git_dirty, sync_summary_json,
	storage_id, output_dir, artifacts_json, progress_json,
	started_at, finished_at, created_at, updated_at, silent_cancel, config_revision, retry_base, workspace_cleaned,
	CASE WHEN status IN ('queued','syncing') THEN (SELECT paused FROM batches WHERE id = jobs.batch_id) ELSE 0 END`

// GetJob fetches a job by ID (including its DependsOn list).
func (s *Store) GetJob(ctx context.Context, id string) (*model.Job, error) {
	return getJob(ctx, s.db, id)
}

func getJob(ctx context.Context, db querier, id string) (*model.Job, error) {
	row := db.QueryRowContext(ctx, `SELECT `+jobSelectCols+` FROM jobs WHERE id = ?`, id)
	j, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: job %s", model.ErrNotFound, id)
	}
	if err != nil {
		return nil, err
	}
	deps, err := listJobDeps(ctx, db, j.ID)
	if err != nil {
		return nil, err
	}
	j.DependsOn = deps
	return j, nil
}

// GetJobByBatchAndName fetches a job by batch ID and name.
func (s *Store) GetJobByBatchAndName(ctx context.Context, batchID, name string) (*model.Job, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+jobSelectCols+` FROM jobs WHERE batch_id = ? AND name = ?`, batchID, name)
	j, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: job %s/%s", model.ErrNotFound, batchID, name)
	}
	if err != nil {
		return nil, err
	}
	deps, err := s.ListJobDeps(ctx, j.ID)
	if err != nil {
		return nil, err
	}
	j.DependsOn = deps
	return j, nil
}

// ListJobs returns jobs matching the filter, ordered by priority DESC, created_at ASC.
func (s *Store) ListJobs(ctx context.Context, filter JobFilter) ([]*model.Job, error) {
	query := `SELECT ` + jobSelectCols + ` FROM jobs`
	var conds []string
	var args []any
	if filter.BatchID != "" {
		conds = append(conds, "batch_id = ?")
		args = append(args, filter.BatchID)
	}
	if filter.Status != "" {
		conds = append(conds, "status = ?")
		args = append(args, string(filter.Status))
	}
	if len(conds) > 0 {
		query += " WHERE " + strings.Join(conds, " AND ")
	}
	query += jobOrder

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var jobs []*model.Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, j)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, j := range jobs {
		deps, err := s.ListJobDeps(ctx, j.ID)
		if err != nil {
			return nil, err
		}
		j.DependsOn = deps
	}
	return jobs, nil
}

// UpdateJob writes execution state only. Queue placement and configuration have separate writers.
func (s *Store) UpdateJob(ctx context.Context, j *model.Job) error {
	return s.persistJob(ctx, j, updateJob)
}

func updateJob(ctx context.Context, db executor, j *model.Job) error {
	if j == nil || j.ID == "" {
		return fmt.Errorf("%w: job id is required", model.ErrInvalidInput)
	}
	j.UpdatedAt = model.NowUnix()

	assignedGPUsJSON, err := marshalJSONOrDefault(j.AssignedGPUs, "[]")
	if err != nil {
		return err
	}
	artifactsJSON, err := marshalJSONOrDefault(j.Artifacts, "[]")
	if err != nil {
		return err
	}
	progressJSON, err := marshalJSONOrDefault(j.Progress, "{}")
	if err != nil {
		return err
	}
	syncSummaryJSON, err := marshalJSONOrDefault(j.SyncSummary, "")
	if err != nil {
		return err
	}

	var exitCode sql.NullInt64
	if j.ExitCode != nil {
		exitCode = sql.NullInt64{Int64: int64(*j.ExitCode), Valid: true}
	}

	res, err := db.ExecContext(ctx, `
		UPDATE jobs SET
			workspace_cleaned = ?, status = ?, assigned_node = ?, assigned_gpus_json = ?,
			execution_id = ?, attempt = ?, retry_base = ?, exit_code = ?, failure_reason = ?,
			git_commit = ?, git_dirty = ?, sync_summary_json = ?, storage_id = ?, output_dir = ?, artifacts_json = ?,
			progress_json = ?, started_at = ?, finished_at = ?, updated_at = ?,
			silent_cancel = CASE WHEN ? THEN 0 WHEN ? THEN 1 ELSE silent_cancel END
		WHERE id = ? AND config_revision = ?`,
		j.WorkspaceCleaned, string(j.Status), j.AssignedNode, assignedGPUsJSON,
		j.ExecutionID, j.Attempt, j.RetryBase, exitCode, j.FailureReason,
		j.GitCommit, boolToInt(j.GitDirty), syncSummaryJSON, j.StorageID, j.OutputDir, artifactsJSON,
		progressJSON, j.StartedAt, j.FinishedAt, j.UpdatedAt,
		j.Status == model.JobStatusQueued && j.ExecutionID == "", j.CancelAcknowledged(), j.ID, j.ConfigRevision,
	)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return fmt.Errorf("%w: job %s removed or configuration changed", model.ErrConflict, j.ID)
	}
	return nil
}

func readProgress(raw string, status model.JobStatus) *model.JobProgress {
	if raw == "" || raw == "{}" || raw == "null" {
		return nil
	}
	var p model.JobProgress
	if json.Unmarshal([]byte(raw), &p) != nil {
		return nil
	}
	// Reports without a stage provide activity evidence only.
	if p.Current == nil || p.Stage == "" {
		if p.UpdatedAt == 0 {
			return nil
		}
		return &model.JobProgress{UpdatedAt: p.UpdatedAt}
	}
	if status != model.JobStatusRunning || p.Stalled(model.NowUnix()) {
		p.StageETASeconds = 0
	}
	return &p
}

func scanJob(row scanner) (*model.Job, error) {
	var j model.Job
	var cmdJSON, reqTagsJSON, envJSON, assignedGPUsJSON, artifactsJSON, progressJSON, syncSummaryJSON string
	var status string
	var exitCode sql.NullInt64
	var cleanWorkspace, gitDirty int

	err := row.Scan(
		&j.ID, &j.BatchID, &j.Name, &cmdJSON, &j.WorkDir, &cleanWorkspace, &j.InjectPython, &j.NodeReq, &reqTagsJSON,
		&j.GPUs, &j.MinVRAMMB, &j.MinDiskGB, &j.CollectGlob, &envJSON, &j.Priority, &status,
		&j.AssignedNode, &assignedGPUsJSON, &j.ExecutionID, &j.Attempt, &j.MaxRetries,
		&exitCode, &j.FailureReason, &j.GitCommit, &gitDirty, &syncSummaryJSON,
		&j.StorageID, &j.OutputDir, &artifactsJSON, &progressJSON,
		&j.StartedAt, &j.FinishedAt, &j.CreatedAt, &j.UpdatedAt, &j.SilentCancel, &j.ConfigRevision, &j.RetryBase, &j.WorkspaceCleaned, &j.BatchPaused,
	)
	if err != nil {
		return nil, err
	}
	j.Status = model.JobStatus(status)
	j.CleanWorkspace = cleanWorkspace != 0
	j.GitDirty = gitDirty != 0
	if exitCode.Valid {
		v := int(exitCode.Int64)
		j.ExitCode = &v
	}
	if err := json.Unmarshal([]byte(cmdJSON), &j.Command); err != nil {
		j.Command = []string{}
	}
	if err := json.Unmarshal([]byte(reqTagsJSON), &j.RequireTags); err != nil {
		j.RequireTags = []string{}
	}
	if err := json.Unmarshal([]byte(envJSON), &j.Env); err != nil {
		j.Env = map[string]string{}
	}
	if err := json.Unmarshal([]byte(assignedGPUsJSON), &j.AssignedGPUs); err != nil {
		j.AssignedGPUs = []string{}
	}
	if err := json.Unmarshal([]byte(artifactsJSON), &j.Artifacts); err != nil {
		j.Artifacts = []model.ArtifactInfo{}
	}
	j.Progress = readProgress(progressJSON, j.Status)
	if syncSummaryJSON != "" && syncSummaryJSON != "null" {
		var ss model.SyncSummary
		if err := json.Unmarshal([]byte(syncSummaryJSON), &ss); err == nil {
			j.SyncSummary = &ss
		}
	}
	return &j, nil
}

// --- Job Dependencies & DAG Cycle Detection ---

// AddJobDep adds a dependency edge (jobID depends on dependsOnJobID).
// It performs DAG cycle detection and returns model.ErrCycleDetected if the edge
// would introduce a cycle.
func (s *Store) AddJobDep(ctx context.Context, jobID, dependsOnJobID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := addJobDep(ctx, tx, jobID, dependsOnJobID); err != nil {
		return err
	}
	return tx.Commit()
}

func addJobDep(ctx context.Context, tx *sql.Tx, jobID, dependsOnJobID string) error {
	if jobID == "" || dependsOnJobID == "" {
		return fmt.Errorf("%w: job_id and depends_on_job_id are required", model.ErrInvalidInput)
	}
	// Walk the upstream chain in one query, including earlier edges in this transaction.
	var hasCycle bool
	err := tx.QueryRowContext(ctx, `
		WITH RECURSIVE upstream(id) AS (
			VALUES (?)
			UNION
			SELECT d.depends_on_job_id FROM job_deps d JOIN upstream u ON d.job_id = u.id
		)
		SELECT EXISTS (SELECT 1 FROM upstream WHERE id = ?)`, dependsOnJobID, jobID).Scan(&hasCycle)
	if err != nil {
		return err
	}
	if hasCycle {
		return fmt.Errorf("%w: %s -> %s", model.ErrCycleDetected, jobID, dependsOnJobID)
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO job_deps (job_id, depends_on_job_id) VALUES (?, ?)
		ON CONFLICT(job_id, depends_on_job_id) DO NOTHING`,
		jobID, dependsOnJobID,
	)
	return err
}

// ListJobDeps returns the IDs of jobs that jobID directly depends on.
func (s *Store) ListJobDeps(ctx context.Context, jobID string) ([]string, error) {
	return listJobDeps(ctx, s.db, jobID)
}

func listJobDeps(ctx context.Context, db querier, jobID string) ([]string, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT depends_on_job_id FROM job_deps WHERE job_id = ? ORDER BY depends_on_job_id ASC`, jobID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	deps := []string{}
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		deps = append(deps, d)
	}
	return deps, rows.Err()
}

// ListJobDependents returns the IDs of jobs that directly depend on jobID.
func (s *Store) ListJobDependents(ctx context.Context, jobID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT job_id FROM job_deps WHERE depends_on_job_id = ? ORDER BY job_id ASC`, jobID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var dependents []string
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		dependents = append(dependents, d)
	}
	return dependents, rows.Err()
}

// RemoveJobDep removes a dependency edge.
func (s *Store) RemoveJobDep(ctx context.Context, jobID, dependsOnJobID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM job_deps WHERE job_id = ? AND depends_on_job_id = ?`, jobID, dependsOnJobID)
	return err
}

// --- Job Metrics CRUD ---

// InsertJobMetric appends a metric point for a job.
func (s *Store) InsertJobMetric(ctx context.Context, m *model.JobMetric) error {
	if m == nil || m.JobID == "" {
		return fmt.Errorf("%w: job_id is required", model.ErrInvalidInput)
	}
	if len(m.Metrics) == 0 && m.Message == "" && m.Config == nil && m.Conclusion == "" {
		return nil
	}
	if m.CreatedAt == 0 {
		m.CreatedAt = model.NowUnix()
	}
	m.Phase = model.MetricPhase(m.Phase)
	if m.Metrics == nil {
		m.Metrics = map[string]float64{}
	}
	metricsJSON, err := marshalJSONOrDefault(m.Metrics, "{}")
	if err != nil {
		return err
	}

	var step sql.NullFloat64
	if m.Step != nil {
		step = sql.NullFloat64{Float64: *m.Step, Valid: true}
	}

	res, err := s.db.ExecContext(ctx, `
		INSERT INTO job_metrics (job_id, execution_id, report_index, phase, step, message, metrics_json, config_json, conclusion, created_at)
		VALUES (?, NULLIF(?, ''), NULLIF(?, 0), ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(job_id, execution_id, report_index) DO NOTHING`,
		m.JobID, m.ExecutionID, m.ReportIndex, m.Phase, step, m.Message, metricsJSON, string(m.Config), m.Conclusion, m.CreatedAt,
	)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	id, err := res.LastInsertId()
	if err == nil {
		m.ID = id
	}
	return nil
}

// ListJobMetrics returns metric points for a job with id > afterID, ordered by id ASC.
func (s *Store) ListJobMetrics(ctx context.Context, jobID string, afterID int64) ([]*model.JobMetric, error) {
	return s.ListJobReports(ctx, jobID, afterID, false)
}

// ListJobReports optionally includes messages, configurations and conclusions without metrics.
func (s *Store) ListJobReports(ctx context.Context, jobID string, afterID int64, includeMessages bool) ([]*model.JobMetric, error) {
	return s.listJobReports(ctx, jobID, "", afterID, includeMessages, false)
}

// ListCurrentJobReports scopes the dashboard to the current attempt while
// retaining the complete history for API clients and diagnostics.
func (s *Store) ListCurrentJobReports(ctx context.Context, jobID string, afterID int64, includeMessages bool) ([]*model.JobMetric, error) {
	return s.listJobReports(ctx, jobID, "", afterID, includeMessages, true)
}

// ListExecutionJobReports returns reports for one specific execution ID.
func (s *Store) ListExecutionJobReports(ctx context.Context, jobID, executionID string, afterID int64, includeMessages bool) ([]*model.JobMetric, error) {
	if executionID == "" {
		return []*model.JobMetric{}, nil
	}
	return s.listJobReports(ctx, jobID, executionID, afterID, includeMessages, false)
}

// CountCurrentJobMetrics uses the same scope as the default metrics endpoint.
func (s *Store) CountCurrentJobMetrics(ctx context.Context, jobID string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM job_metrics m JOIN jobs j ON j.id=m.job_id
		WHERE m.job_id=? AND j.execution_id<>'' AND m.execution_id=j.execution_id
		AND m.metrics_json NOT IN ('', 'null', '{}')`, jobID).Scan(&n)
	return n, err
}

func (s *Store) listJobReports(ctx context.Context, jobID, executionID string, afterID int64, includeMessages, current bool) ([]*model.JobMetric, error) {
	query := `SELECT m.id, m.job_id, COALESCE(m.execution_id, ''), COALESCE(m.report_index, 0),
		COALESCE(m.phase, ''), m.step, COALESCE(m.message, ''), m.metrics_json, m.config_json, m.conclusion, m.created_at
		FROM job_metrics m JOIN jobs j ON j.id = m.job_id
		WHERE m.job_id = ? AND m.id > ?
		AND (m.metrics_json NOT IN ('', 'null', '{}') OR (? AND (m.message <> '' OR m.config_json <> '' OR m.conclusion <> '')))`
	args := []any{jobID, afterID, includeMessages}
	if executionID != "" {
		query += ` AND m.execution_id = ?`
		args = append(args, executionID)
	} else if current {
		query += ` AND j.execution_id <> '' AND m.execution_id = j.execution_id`
	}
	rows, err := s.db.QueryContext(ctx, query+" ORDER BY m.id ASC", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*model.JobMetric
	for rows.Next() {
		var m model.JobMetric
		var step sql.NullFloat64
		var metricsJSON, configJSON string
		if err := rows.Scan(&m.ID, &m.JobID, &m.ExecutionID, &m.ReportIndex, &m.Phase, &step, &m.Message, &metricsJSON, &configJSON, &m.Conclusion, &m.CreatedAt); err != nil {
			return nil, err
		}
		if configJSON != "" {
			m.Config = json.RawMessage(configJSON)
		}
		m.Phase = model.MetricPhase(m.Phase)
		if step.Valid {
			v := step.Float64
			m.Step = &v
		}
		if err := json.Unmarshal([]byte(metricsJSON), &m.Metrics); err != nil || m.Metrics == nil {
			m.Metrics = map[string]float64{}
		}
		out = append(out, &m)
	}
	return out, rows.Err()
}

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

// --- Node Usage CRUD ---

// AppendNodeUsage records a host & GPU resource usage sample for a node.
func (s *Store) AppendNodeUsage(ctx context.Context, u *model.NodeUsage) error {
	if u == nil || u.NodeID == "" {
		return fmt.Errorf("%w: node_id is required", model.ErrInvalidInput)
	}
	if u.CreatedAt == 0 {
		u.CreatedAt = model.NowUnix()
	}
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO node_usage (
			node_id, cpu_percent, mem_used_mb, mem_total_mb,
			gpu_util_avg, vram_used_mb, vram_total_mb, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		u.NodeID, u.CPUPercent, u.MemUsedMB, u.MemTotalMB,
		u.GPUUtilAvg, u.VRAMUsedMB, u.VRAMTotalMB, u.CreatedAt,
	)
	if err != nil {
		return err
	}
	if id, err := res.LastInsertId(); err == nil {
		u.ID = id
	}
	return nil
}

// DeleteNodeUsageBefore also expires samples from offline and removed nodes.
func (s *Store) DeleteNodeUsageBefore(ctx context.Context, cutoff int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM node_usage WHERE created_at < ?`, cutoff)
	return err
}

// ListNodeUsage returns node usage samples for nodeID with created_at >= sinceUnix, ordered by created_at ASC.
func (s *Store) ListNodeUsage(ctx context.Context, nodeID string, sinceUnix int64) ([]*model.NodeUsage, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, node_id, cpu_percent, mem_used_mb, mem_total_mb,
			gpu_util_avg, vram_used_mb, vram_total_mb, created_at
		FROM node_usage
		WHERE node_id = ? AND created_at >= ?
		ORDER BY created_at ASC, id ASC`, nodeID, sinceUnix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*model.NodeUsage
	for rows.Next() {
		var u model.NodeUsage
		if err := rows.Scan(
			&u.ID, &u.NodeID, &u.CPUPercent, &u.MemUsedMB, &u.MemTotalMB,
			&u.GPUUtilAvg, &u.VRAMUsedMB, &u.VRAMTotalMB, &u.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, &u)
	}
	return out, rows.Err()
}

// --- Settings CRUD ---

// GetSettings returns all key-value pairs stored in the settings table.
func (s *Store) GetSettings(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]string)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// SetSettings upserts the provided key-value pairs into the settings table.
func (s *Store) SetSettings(ctx context.Context, kv map[string]string) error {
	if len(kv) == 0 {
		return nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	now := model.NowUnix()
	for k, v := range kv {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO settings (key, value, updated_at) VALUES (?, ?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
			k, v, now,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}
