package store

import (
	"database/sql"
	"fmt"
)

const currentSchemaVersion = 21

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
			return fmt.Errorf("incompatible database schema at %s (unversioned): remove this file and restart tarmac server", dbLoc)
		}
		if _, err := tx.Exec(schemaSQL); err != nil {
			return fmt.Errorf("init schema: %w", err)
		}
	case currentSchemaVersion - 1:
		if _, err := tx.Exec(migrateV20ToV21); err != nil {
			return fmt.Errorf("upgrade schema v%d -> v%d in %s: %w", version, currentSchemaVersion, dbLoc, err)
		}
	case currentSchemaVersion:
	default:
		return fmt.Errorf("unsupported database schema version %d at %s (expected %d or %d): remove this file and restart tarmac server", version, dbLoc, currentSchemaVersion-1, currentSchemaVersion)
	}

	if version != currentSchemaVersion {
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", currentSchemaVersion)); err != nil {
			return fmt.Errorf("set schema version: %w", err)
		}
	}
	return tx.Commit()
}
