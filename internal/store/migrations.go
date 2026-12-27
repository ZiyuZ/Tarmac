package store

import (
	"database/sql"
	"fmt"
)

const currentSchemaVersion = 23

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
			return fmt.Errorf("incompatible database schema at %s (unversioned): check the database path or restore a compatible backup", dbLoc)
		}
		if _, err := tx.Exec(schemaSQL); err != nil {
			return fmt.Errorf("init schema: %w", err)
		}
	case 19: // v0.14.1 was the last published release. v20 shipped in development builds.
		if _, err := tx.Exec(`
			ALTER TABLE jobs ADD COLUMN failure_kind TEXT NOT NULL DEFAULT '';
			ALTER TABLE job_attempts ADD COLUMN failure_kind TEXT NOT NULL DEFAULT '';
			DROP INDEX IF EXISTS idx_jobs_batch;
			CREATE INDEX IF NOT EXISTS idx_jobs_batch_order ON jobs(batch_id, priority DESC, created_at, id);`); err != nil {
			return fmt.Errorf("upgrade schema v19 in %s: %w", dbLoc, err)
		}
		fallthrough
	case 20:
		if _, err := tx.Exec(migrateV20ToV21); err != nil {
			return fmt.Errorf("upgrade schema v%d -> v%d in %s: %w", version, currentSchemaVersion, dbLoc, err)
		}
		fallthrough
	case 21:
		if _, err := tx.Exec("ALTER TABLE nodes ADD COLUMN extra_disk_paths_json TEXT NOT NULL DEFAULT '[]'"); err != nil {
			return fmt.Errorf("upgrade node disk paths in %s: %w", dbLoc, err)
		}
		fallthrough
	case 22:
		if _, err := tx.Exec("ALTER TABLE nodes ADD COLUMN disk_guard_min_free_gb INTEGER NOT NULL DEFAULT 0"); err != nil {
			return fmt.Errorf("upgrade node disk thresholds in %s: %w", dbLoc, err)
		}
	case currentSchemaVersion:
	default:
		return fmt.Errorf("unsupported database schema version %d at %s (expected v19–v23): check the database path or upgrade through v0.14.1", version, dbLoc)
	}

	// Early v21 builds retained a NOT NULL token without a default, blocking
	// new resource registrations. Remove it and the obsolete SSH secret.
	for _, col := range [][2]string{{"external_resources", "token"}, {"nodes", "password_enc"}} {
		var exists bool
		if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info(?) WHERE name=?)", col[0], col[1]).Scan(&exists); err != nil {
			return err
		}
		if exists {
			if _, err := tx.Exec("ALTER TABLE " + col[0] + " DROP COLUMN " + col[1]); err != nil {
				return fmt.Errorf("remove legacy %s.%s: %w", col[0], col[1], err)
			}
		}
	}

	if version != currentSchemaVersion {
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", currentSchemaVersion)); err != nil {
			return fmt.Errorf("set schema version: %w", err)
		}
	}
	return tx.Commit()
}
