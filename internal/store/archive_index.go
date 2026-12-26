package store

import (
	"context"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// Use the same predicates for header counts, expanded rows, and cross-page
// selection. The client supplies the status codes matching localized labels.
type ArchiveSearch struct {
	Query  string
	Labels []string
}

const archivedJobs = "batch_id IN (SELECT id FROM batches WHERE archived = 1)"
const archiveMatch = `(
    instr(lower(batch_id), ?1) > 0 OR instr(lower(name), ?1) > 0 OR instr(lower(id), ?1) > 0
    OR instr(status, ?1) > 0 OR instr(?2, ',' || status || ',') > 0
    OR instr(lower(assigned_node), ?1) > 0 OR instr(lower(nullif(node_req, 'auto')), ?1) > 0
    OR instr(lower(failure_reason), ?1) > 0
    OR batch_id IN (SELECT id FROM batches WHERE archived = 1 AND instr(lower(project_dir), ?1) > 0)
    OR instr(lower((SELECT group_concat(value, ' ') FROM json_each(command_json))), ?1) > 0
)`

func (s ArchiveSearch) predicate() (string, []any) {
	q := strings.ToLower(strings.TrimSpace(s.Query))
	if q == "" {
		return "1", nil
	}
	return archiveMatch, []any{q, "," + strings.Join(s.Labels, ",") + ","}
}

type ArchiveSummary struct {
	BatchID string          `json:"batch_id"`
	Status  model.JobStatus `json:"status"`
	Name    string          `json:"name"`
	Total   int             `json:"total"`
	Matched int             `json:"matched"`
}

// Even during search the purge preview needs the size of the whole batch.
func (s *Store) ArchiveCounts(ctx context.Context, search ArchiveSearch) ([]ArchiveSummary, error) {
	match, args := search.predicate()
	rows, err := s.db.QueryContext(ctx, `
        SELECT batch_id, status, min(name), count(*), sum(CASE WHEN `+match+` THEN 1 ELSE 0 END)
        FROM jobs WHERE `+archivedJobs+` GROUP BY batch_id, status`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ArchiveSummary{}
	for rows.Next() {
		var row ArchiveSummary
		if err := rows.Scan(&row.BatchID, &row.Status, &row.Name, &row.Total, &row.Matched); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (s *Store) ArchivePage(ctx context.Context, search ArchiveSearch, batch string, status model.JobStatus, offset int) ([]*model.Job, error) {
	match, args := search.predicate()
	query := "SELECT " + jobSelectCols + " FROM jobs WHERE " + match + " AND " + archivedJobs + " AND batch_id = ?"
	args = append(args, batch)
	if status != "" {
		query += " AND status = ?"
		args = append(args, status)
	}
	return queryJobs(ctx, s.db, query+jobOrder+" LIMIT 30 OFFSET ?", append(args, offset)...)
}

// Only explicit multi-selection needs the identity of every archived attempt.
// The command palette has a fixed result limit and only searches identifiers.
type ArchiveEntry struct {
	ID          string          `json:"id"`
	BatchID     string          `json:"batch_id"`
	Name        string          `json:"name"`
	Status      model.JobStatus `json:"status"`
	Attempt     int             `json:"attempt"`
	ExecutionID string          `json:"execution_id,omitempty"`
	Match       bool            `json:"match,omitempty"`
}

func (s *Store) ArchiveEntries(ctx context.Context, search ArchiveSearch, palette bool) ([]ArchiveEntry, error) {
	match, args := search.predicate()
	suffix := ""
	if palette {
		match, args = "1", []any{strings.ToLower(strings.TrimSpace(search.Query))}
		suffix = " AND (instr(lower(name), ?1) OR instr(lower(id), ?1) OR instr(lower(batch_id), ?1))" + jobOrder + " LIMIT 40"
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, batch_id, name, status, attempt, execution_id,
        CASE WHEN `+match+` THEN 1 ELSE 0 END FROM jobs WHERE `+archivedJobs+suffix, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ArchiveEntry{}
	for rows.Next() {
		var j ArchiveEntry
		if err := rows.Scan(&j.ID, &j.BatchID, &j.Name, &j.Status, &j.Attempt, &j.ExecutionID, &j.Match); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}
