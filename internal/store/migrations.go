package store

import (
	"database/sql"
	"fmt"
)

const currentSchemaVersion = 20

var requiredSchemaColumns = map[string][]string{
	"external_resources": {"node_id", "project", "name", "path", "token"},
	"nodes":              {"id", "kind", "auto_connect", "resource_root", "worker_url", "cpu_percent", "mem_used_mb", "disk_free_gb", "os_info", "hostname"},
	"batches":            {"id", "priority", "on_failure", "notify_on", "summary_cursor_at", "archived_at", "archive_token", "purge_pending", "purge_error", "paused", "ttl_sec", "expires_at"},
	"jobs":               {"failure_kind", "storage_id", "id", "batch_id", "name", "sync_summary_json", "status", "clean_workspace", "workspace_cleaned", "inject_python", "attempt", "execution_id", "silent_cancel", "config_revision", "retry_base", "max_retries"},
	"job_attempts":       {"failure_kind", "storage_id", "job_id", "output_dir", "output_removed", "attempt", "execution_id", "status", "assigned_node", "exit_code", "failure_reason", "started_at", "finished_at", "config_revision"},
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
		if _, err := tx.Exec(schemaSQL + purgeSchema + storageSchema + nodeConnectionSchema + batchPauseSchema + resourceSchema + externalResourceSchema + jobRevisionSchema + retrySchema + workspaceSchema + batchRetentionSchema + batchPrioritySchema + storageSnapshotsSchema + schemaV20); err != nil {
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
		fallthrough
	case 19:
		if _, err := tx.Exec(schemaV20); err != nil {
			return fmt.Errorf("upgrade failure categories in %s: %w", dbLoc, err)
		}
		for _, table := range []string{"jobs", "job_attempts"} {
			if _, err := tx.Exec(`UPDATE ` + table + ` SET failure_kind=CASE
				WHEN failure_reason LIKE '%write restricted: only output, temp, and managed resource dirs are writable%' THEN 'write_restriction_suspected'
				WHEN failure_reason LIKE 'exit 137 (suspected OOM%' THEN 'oom_suspected'
				WHEN failure_reason LIKE 'exit %' THEN 'exit_code'
				WHEN failure_reason LIKE 'worker lost execution%' THEN 'worker_lost'
				WHEN failure_reason LIKE 'sync failed:%' OR failure_reason LIKE 'clean_workspace cannot%' THEN 'sync_failed'
				WHEN failure_reason LIKE 'worker exec failed:%' THEN 'admission_failed'
				WHEN failure_reason='upstream job failed/cancelled' THEN 'dependency_failed'
				ELSE '' END WHERE status IN ('failed','blocked')`); err != nil {
				return fmt.Errorf("classify historical failures: %w", err)
			}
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
