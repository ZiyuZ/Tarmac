package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// A nil project selects the entire node. A pointer to "" selects shared rows.
func (s *Store) ListExternalResources(ctx context.Context, node string, project *string) ([]model.ExternalResource, error) {
	query := "SELECT project, name, path, token FROM external_resources WHERE node_id = ?"
	args := []any{node}
	if project != nil {
		query += " AND project = ?"
		args = append(args, *project)
	}
	rows, err := s.db.QueryContext(ctx, query+" ORDER BY project, name", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.ExternalResource{}
	for rows.Next() {
		var entry model.ExternalResource
		if err := rows.Scan(&entry.Project, &entry.Name, &entry.Path, &entry.Token); err != nil {
			return nil, err
		}
		out = append(out, entry)
	}
	return out, rows.Err()
}

// A write always gets a fresh generation, even when the registered path stays
// the same. A stale edit cannot re-create an entry removed by another client.
func (s *Store) SaveExternalResource(ctx context.Context, node string, ref model.ExternalResource) error {
	if (ref.Project != "" && !model.ValidProjectName(ref.Project)) || !model.ValidExternalName(ref.Name) || !model.ValidExternalPath(ref.Path) {
		return fmt.Errorf("%w: expected a resource name and an absolute path on the node", model.ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if ref.Token == "" {
		_, err = tx.ExecContext(ctx, `INSERT INTO external_resources(node_id, project, name, path, token)
			VALUES(?, ?, ?, ?, hex(randomblob(16)))`, node, ref.Project, ref.Name, ref.Path)
		if isUniqueConstraintErr(err) {
			return fmt.Errorf("%w: external resource %q", model.ErrAlreadyExists, ref.Name)
		}
		if err != nil {
			return err
		}
	} else {
		if err := checkReferenceChange(tx.ExecContext(ctx, `UPDATE external_resources SET path = ?, token = hex(randomblob(16))
			WHERE node_id = ? AND project = ? AND name = ? AND token = ?`, ref.Path, node, ref.Project, ref.Name, ref.Token)); err != nil {
			return err
		}
	}
	// A Linux process has a per-environment-string limit. Bound each half
	// before committing so an oversized registry cannot break future jobs.
	data, err := resourceMapping(ctx, tx, node, ref.Project, false)
	if err != nil {
		return err
	}
	if len(data) > 60*1024 {
		return fmt.Errorf("%w: external resource paths exceed 60 KiB for this scope", model.ErrInvalidInput)
	}
	return tx.Commit()
}

func (s *Store) UnlinkExternalResource(ctx context.Context, node string, ref model.ExternalResource) error {
	return checkReferenceChange(s.db.ExecContext(ctx, `DELETE FROM external_resources
		WHERE node_id = ? AND project = ? AND name = ? AND token = ?`, node, ref.Project, ref.Name, ref.Token))
}

func checkReferenceChange(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return fmt.Errorf("%w: external resource changed or removed, refresh the listing", model.ErrConflict)
	}
	return err
}

// ExternalResourceEnv takes one snapshot of the two visible scopes. A slash
// cannot occur in a name, so even identical names have distinct keys.
func (s *Store) ExternalResourceEnv(ctx context.Context, node, project string) (string, error) {
	data, err := resourceMapping(ctx, s.db, node, project, true)
	return string(data), err
}

func resourceMapping(ctx context.Context, db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, node, project string, includeShared bool) ([]byte, error) {
	rows, err := db.QueryContext(ctx, `SELECT project, name, path FROM external_resources
		WHERE node_id = ? AND (project = ? OR (? AND project = ''))`, node, project, includeShared)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	paths := map[string]string{}
	for rows.Next() {
		var scope, name, path string
		if err := rows.Scan(&scope, &name, &path); err != nil {
			return nil, err
		}
		if scope == "" {
			name = "shared/" + name
		}
		paths[name] = path
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return json.Marshal(paths)
}
