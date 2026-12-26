package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

type executionJSON struct {
	gpus, artifacts, progress, syncSummary string
}

func encodeExecution(j *model.Job) (data executionJSON, err error) {
	data.gpus, err = marshalJSONOrDefault(j.AssignedGPUs, "[]")
	if err != nil {
		return
	}
	data.artifacts, err = marshalJSONOrDefault(j.Artifacts, "[]")
	if err != nil {
		return
	}
	data.progress, err = marshalJSONOrDefault(j.Progress, "{}")
	if err != nil {
		return
	}
	data.syncSummary, err = marshalJSONOrDefault(j.SyncSummary, "")
	return
}

// JobFilter specifies optional filters for ListJobs.
type JobFilter struct {
	BatchID  string
	Status   model.JobStatus
	Archived *bool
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
	data, err := encodeExecution(j)
	if err != nil {
		return err
	}

	_, err = db.ExecContext(ctx, `
		INSERT INTO jobs (
			id, batch_id, name, command_json, work_dir, clean_workspace, inject_python, node_req, require_tags_json,
			gpus, min_vram_mb, min_disk_gb, collect_glob, env_json, priority, status,
			assigned_node, assigned_gpus_json, execution_id, attempt, max_retries,
			exit_code, failure_reason, failure_kind, git_commit, git_dirty, sync_summary_json,
			storage_id, output_dir, artifacts_json, progress_json,
			started_at, finished_at, created_at, updated_at, config_revision, retry_base, workspace_cleaned
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		j.ID, j.BatchID, j.Name, cmdJSON, j.WorkDir, boolToInt(j.CleanWorkspace), j.InjectPython, j.NodeReq, reqTagsJSON,
		j.GPUs, j.MinVRAMMB, j.MinDiskGB, j.CollectGlob, envJSON, j.Priority, string(j.Status),
		j.AssignedNode, data.gpus, j.ExecutionID, j.Attempt, j.MaxRetries,
		j.ExitCode, j.FailureReason, j.FailureKind, j.GitCommit, boolToInt(j.GitDirty), data.syncSummary,
		j.StorageID, j.OutputDir, data.artifacts, data.progress,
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
	exit_code, failure_reason, failure_kind, git_commit, git_dirty, sync_summary_json,
	storage_id, output_dir, artifacts_json, progress_json,
	started_at, finished_at, created_at, updated_at, silent_cancel, config_revision, retry_base, workspace_cleaned,
	CASE WHEN status IN ('queued','syncing') THEN (SELECT paused FROM batches WHERE id = jobs.batch_id) ELSE 0 END,
	(SELECT json_group_array(depends_on_job_id ORDER BY depends_on_job_id) FROM job_deps WHERE job_id = jobs.id)`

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
	return j, err
}

// GetJobByBatchAndName fetches a job by batch ID and name.
func (s *Store) GetJobByBatchAndName(ctx context.Context, batchID, name string) (*model.Job, error) {
	row := s.db.QueryRowContext(ctx, `SELECT `+jobSelectCols+` FROM jobs WHERE batch_id = ? AND name = ?`, batchID, name)
	j, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: job %s/%s", model.ErrNotFound, batchID, name)
	}
	return j, err
}

// ListAssignedExecutions returns only the identities needed to check a
// worker heartbeat. Load the job and its dependencies only if it went missing.
func (s *Store) ListAssignedExecutions(ctx context.Context, nodeID string) ([]AssignedExecution, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, execution_id FROM jobs
 WHERE assigned_node = ? AND execution_id <> ''
 AND status IN ('queued','syncing','running','collecting')
 ORDER BY CASE status WHEN 'queued' THEN 1 WHEN 'syncing' THEN 2 WHEN 'running' THEN 3 ELSE 4 END,
 priority DESC, created_at, id`, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AssignedExecution
	for rows.Next() {
		var ex AssignedExecution
		if err := rows.Scan(&ex.JobID, &ex.ExecutionID); err != nil {
			return nil, err
		}
		out = append(out, ex)
	}
	return out, rows.Err()
}

type AssignedExecution struct {
	JobID, ExecutionID string
}

// ListJobs returns jobs matching the filter, ordered by priority DESC, created_at ASC.
func (s *Store) ListJobs(ctx context.Context, filter JobFilter) ([]*model.Job, error) {
	return listJobs(ctx, s.db, filter)
}

func listJobs(ctx context.Context, db querier, filter JobFilter) ([]*model.Job, error) {
	query := `SELECT ` + jobSelectCols + ` FROM jobs`
	var conds []string
	var args []any
	if filter.BatchID != "" {
		conds = append(conds, "batch_id = ?")
		args = append(args, filter.BatchID)
	}
	if filter.Archived != nil {
		conds = append(conds, "batch_id IN (SELECT id FROM batches WHERE archived=?)")
		args = append(args, *filter.Archived)
	}
	if filter.Status != "" {
		conds = append(conds, "status = ?")
		args = append(args, string(filter.Status))
	}
	if len(conds) > 0 {
		query += " WHERE " + strings.Join(conds, " AND ")
	}
	return queryJobs(ctx, db, query+jobOrder, args...)
}

func queryJobs(ctx context.Context, db querier, query string, args ...any) ([]*model.Job, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	jobs := []*model.Job{}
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

	data, err := encodeExecution(j)
	if err != nil {
		return err
	}

	res, err := db.ExecContext(ctx, `
		UPDATE jobs SET
			workspace_cleaned = ?, status = ?, assigned_node = ?, assigned_gpus_json = ?,
			execution_id = ?, attempt = ?, retry_base = ?, exit_code = ?, failure_reason = ?, failure_kind = ?,
			git_commit = ?, git_dirty = ?, sync_summary_json = ?, storage_id = ?, output_dir = ?, artifacts_json = ?,
			progress_json = ?, started_at = ?, finished_at = ?, updated_at = ?,
			silent_cancel = CASE WHEN ? THEN 0 WHEN ? THEN 1 ELSE silent_cancel END
		WHERE id = ? AND config_revision = ?`,
		j.WorkspaceCleaned, string(j.Status), j.AssignedNode, data.gpus,
		j.ExecutionID, j.Attempt, j.RetryBase, j.ExitCode, j.FailureReason, j.FailureKind,
		j.GitCommit, boolToInt(j.GitDirty), data.syncSummary, j.StorageID, j.OutputDir, data.artifacts,
		data.progress, j.StartedAt, j.FinishedAt, j.UpdatedAt,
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
	var status, depsJSON string
	var exitCode sql.NullInt64
	var cleanWorkspace, gitDirty int

	err := row.Scan(
		&j.ID, &j.BatchID, &j.Name, &cmdJSON, &j.WorkDir, &cleanWorkspace, &j.InjectPython, &j.NodeReq, &reqTagsJSON,
		&j.GPUs, &j.MinVRAMMB, &j.MinDiskGB, &j.CollectGlob, &envJSON, &j.Priority, &status,
		&j.AssignedNode, &assignedGPUsJSON, &j.ExecutionID, &j.Attempt, &j.MaxRetries,
		&exitCode, &j.FailureReason, &j.FailureKind, &j.GitCommit, &gitDirty, &syncSummaryJSON,
		&j.StorageID, &j.OutputDir, &artifactsJSON, &progressJSON,
		&j.StartedAt, &j.FinishedAt, &j.CreatedAt, &j.UpdatedAt, &j.SilentCancel, &j.ConfigRevision, &j.RetryBase, &j.WorkspaceCleaned, &j.BatchPaused, &depsJSON,
	)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(depsJSON), &j.DependsOn); err != nil {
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
