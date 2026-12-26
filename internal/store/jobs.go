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

type AssignedExecution struct {
	JobID, ExecutionID string
}

type JobSubmission struct {
	Job             *model.Job
	Options         model.JobOptions
	InheritPriority bool
}

const jobSelectCols = `
	id, batch_id, name, command_json, work_dir, clean_workspace, inject_python, node_req, require_tags_json,
	gpus, min_vram_mb, min_disk_gb, collect_glob, env_json, priority, status,
	assigned_node, assigned_gpus_json, execution_id, attempt, max_retries,
	exit_code, failure_reason, failure_kind, git_commit, git_dirty, sync_summary_json,
	output_dir, artifacts_json, progress_json,
	started_at, finished_at, created_at, updated_at, silent_cancel, config_revision, retry_base, workspace_cleaned,
	CASE WHEN status IN ('queued','syncing') THEN (SELECT paused FROM batches WHERE id = jobs.batch_id) ELSE 0 END,
	(SELECT json_group_array(depends_on_job_id ORDER BY depends_on_job_id) FROM job_deps WHERE job_id = jobs.id)`

const attemptColumns = `attempt, execution_id, status, assigned_node, exit_code, failure_reason, started_at, finished_at`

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
			output_dir, artifacts_json, progress_json,
			started_at, finished_at, created_at, updated_at, config_revision, retry_base, workspace_cleaned
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		j.ID, j.BatchID, j.Name, cmdJSON, j.WorkDir, j.CleanWorkspace, j.InjectPython, j.NodeReq, reqTagsJSON,
		j.GPUs, j.MinVRAMMB, j.MinDiskGB, j.CollectGlob, envJSON, j.Priority, string(j.Status),
		j.AssignedNode, data.gpus, j.ExecutionID, j.Attempt, j.MaxRetries,
		j.ExitCode, j.FailureReason, j.FailureKind, j.GitCommit, j.GitDirty, data.syncSummary,
		j.OutputDir, data.artifacts, data.progress,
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
	return jobs, rows.Err()
}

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
			git_commit = ?, git_dirty = ?, sync_summary_json = ?, output_dir = ?, artifacts_json = ?,
			progress_json = ?, started_at = ?, finished_at = ?, updated_at = ?,
			silent_cancel = CASE WHEN ? THEN 0 WHEN ? THEN 1 ELSE silent_cancel END
		WHERE id = ? AND config_revision = ?`,
		j.WorkspaceCleaned, string(j.Status), j.AssignedNode, data.gpus,
		j.ExecutionID, j.Attempt, j.RetryBase, j.ExitCode, j.FailureReason, j.FailureKind,
		j.GitCommit, j.GitDirty, data.syncSummary, j.OutputDir, data.artifacts,
		data.progress, j.StartedAt, j.FinishedAt, j.UpdatedAt,
		j.Status == model.JobStatusQueued && j.ExecutionID == "", j.CancelAcknowledged(), j.ID, j.ConfigRevision,
	)
	if err != nil {
		return err
	}
	if affected, err := res.RowsAffected(); err != nil {
		return err
	} else if affected == 0 {
		return fmt.Errorf("%w: job %s removed or configuration changed", model.ErrConflict, j.ID)
	}
	return nil
}

func (s *Store) SetSilentCancel(ctx context.Context, j *model.Job, silent bool) error {
	result, err := s.db.ExecContext(ctx, `UPDATE jobs SET silent_cancel = ?
        WHERE id = ? AND COALESCE(execution_id, '') = ? AND attempt = ?
        AND status IN ('queued','syncing','running','collecting')`, silent, j.ID, j.ExecutionID, j.Attempt)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return model.ErrNotFound
	}
	j.SilentCancel = silent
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

	err := row.Scan(
		&j.ID, &j.BatchID, &j.Name, &cmdJSON, &j.WorkDir, &j.CleanWorkspace, &j.InjectPython, &j.NodeReq, &reqTagsJSON,
		&j.GPUs, &j.MinVRAMMB, &j.MinDiskGB, &j.CollectGlob, &envJSON, &j.Priority, &status,
		&j.AssignedNode, &assignedGPUsJSON, &j.ExecutionID, &j.Attempt, &j.MaxRetries,
		&exitCode, &j.FailureReason, &j.FailureKind, &j.GitCommit, &j.GitDirty, &syncSummaryJSON,
		&j.OutputDir, &artifactsJSON, &progressJSON,
		&j.StartedAt, &j.FinishedAt, &j.CreatedAt, &j.UpdatedAt, &j.SilentCancel, &j.ConfigRevision, &j.RetryBase, &j.WorkspaceCleaned, &j.BatchPaused, &depsJSON,
	)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(depsJSON), &j.DependsOn); err != nil {
		return nil, err
	}
	j.Status = model.JobStatus(status)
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

// --- Attempts ---

func (s *Store) ListJobAttempts(ctx context.Context, jobID string) ([]model.JobAttempt, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+attemptColumns+`, failure_kind, output_dir, output_removed, config_revision FROM job_attempts
		WHERE job_id = ? ORDER BY attempt`, jobID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.JobAttempt{}
	for rows.Next() {
		var a model.JobAttempt
		if err := rows.Scan(&a.Attempt, &a.ExecutionID, &a.Status, &a.AssignedNode, &a.ExitCode,
			&a.FailureReason, &a.StartedAt, &a.FinishedAt, &a.FailureKind, &a.OutputDir, &a.OutputRemoved, &a.ConfigRevision); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) persistJob(ctx context.Context, j *model.Job, write func(context.Context, executor, *model.Job) error) error {
	if j == nil || !j.Status.IsTerminal() || j.Attempt < 1 || j.ExecutionID == "" {
		return write(ctx, s.db, j)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := write(ctx, tx, j); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO job_attempts (job_id, `+attemptColumns+`, failure_kind, output_dir, config_revision)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(job_id, attempt) DO NOTHING`,
		j.ID, j.Attempt, j.ExecutionID, j.Status, j.AssignedNode, j.ExitCode, j.FailureReason, j.StartedAt, j.FinishedAt, j.FailureKind, j.OutputDir, j.ConfigRevision)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) RequeueFailedJob(ctx context.Context, job *model.Job) error {
	if job == nil || job.Status != model.JobStatusFailed || job.Attempt < 1 || job.ExecutionID == "" {
		return fmt.Errorf("%w: expected a failed execution", model.ErrInvalidInput)
	}
	queued := *job
	queued.ResetForQueue()
	queued.FailureReason = job.FailureReason
	queued.FailureKind = job.FailureKind
	err := s.persistJob(ctx, job, func(ctx context.Context, db executor, _ *model.Job) error {
		return updateJob(ctx, db, &queued)
	})
	if err == nil {
		*job = queued
	}
	return err
}

func (s *Store) RequeueRestartedJob(ctx context.Context, job *model.Job) error {
	if job == nil || !job.Status.IsTerminal() || job.Attempt < 1 || job.ExecutionID == "" {
		return fmt.Errorf("%w: expected a completed execution", model.ErrInvalidInput)
	}
	queued := *job
	queued.RetryBase = job.Attempt
	queued.ResetForQueue()
	err := s.persistJob(ctx, job, func(ctx context.Context, db executor, _ *model.Job) error {
		return updateJob(ctx, db, &queued)
	})
	if err == nil {
		*job = queued
	}
	return err
}

// --- Submission, Retry & Dependencies ---

func (s *Store) SubmitJobs(ctx context.Context, batch *model.Batch, jobs []JobSubmission) (*model.Batch, error) {
	if len(jobs) == 0 {
		return nil, fmt.Errorf("%w: jobs list is required", model.ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	if err := insertBatch(ctx, tx, batch, true); err != nil {
		return nil, err
	}
	stored, err := getBatch(ctx, tx, batch.ID)
	if err != nil {
		return nil, err
	}
	if batch.TTLSec != 0 && batch.TTLSec != stored.TTLSec {
		return nil, fmt.Errorf("%w: appending cannot change batch retention. Omit ttl_sec to inherit it or create a separate batch", model.ErrConflict)
	}
	if err := validateBatchNotifier(ctx, tx, batch, stored); err != nil {
		return nil, err
	}
	if err := insertJobs(ctx, tx, stored, jobs); err != nil {
		return nil, err
	}
	return commitQueuedJobs(ctx, tx, batch.ID)
}

func insertJobs(ctx context.Context, tx *sql.Tx, batch *model.Batch, jobs []JobSubmission) error {
	for _, sub := range jobs {
		job, options := sub.Job, sub.Options
		if job == nil || job.BatchID != batch.ID {
			return fmt.Errorf("%w: expected jobs for batch %s", model.ErrInvalidInput, batch.ID)
		}
		if options.WorkDir == nil && job.WorkDir == "" {
			options.WorkDir = &batch.ProjectDir
		}
		if sub.InheritPriority {
			job.Priority = batch.Priority
		}
		if err := options.Apply(job); err != nil {
			return err
		}
		if err := insertJob(ctx, tx, job); err != nil {
			return err
		}
	}
	for _, sub := range jobs {
		if err := insertDependencies(ctx, tx, sub.Job); err != nil {
			return err
		}
	}
	return nil
}

func insertDependencies(ctx context.Context, tx *sql.Tx, job *model.Job) error {
	batchID := job.BatchID
	seen := make(map[string]bool)
	deps := make([]string, 0, len(job.DependsOn))
	for _, ref := range job.DependsOn {
		var id string
		err := tx.QueryRowContext(ctx, `
				SELECT id FROM jobs WHERE (batch_id = ? AND name = ?) OR id = ?
				ORDER BY (batch_id = ? AND name = ?) DESC LIMIT 1`,
			batchID, ref, ref, batchID, ref).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: job %q depends on unknown job %q", model.ErrInvalidInput, job.Name, ref)
		}
		if err != nil {
			return err
		}
		if seen[id] {
			continue
		}
		if err := addJobDep(ctx, tx, job.ID, id); err != nil {
			return fmt.Errorf("job %q depends on %q: %w", job.Name, ref, err)
		}
		seen[id] = true
		deps = append(deps, id)
	}
	job.DependsOn = deps
	return nil
}

func validateBatchNotifier(ctx context.Context, tx *sql.Tx, requested, stored *model.Batch) error {
	policy, ref := stored.NotifyOn, stored.NotifierRef
	name, target := model.ParseNotifierRef(ref)
	if requested.NotifierRef != "" && requested.NotifierRef != ref {
		wantName, wantTarget := model.ParseNotifierRef(requested.NotifierRef)
		if wantName != name || wantTarget != target {
			return fmt.Errorf("%w: this batch has a different notifier_ref. Edit the batch recipient explicitly or create a new batch", model.ErrConflict)
		}
	}
	if policy == model.NotifyNone && requested.NotifierRef != "" && requested.NotifyOn != model.NotifyNone {
		return fmt.Errorf("%w: notifications are disabled for this batch. Edit the batch notification policy or create a new batch", model.ErrConflict)
	}
	if policy == model.NotifyNone || ref == "" {
		return nil
	}
	return validateDestination(ctx, tx, name, target)
}

func validateDestination(ctx context.Context, tx *sql.Tx, name, target string) error {
	if name == "" {
		return fmt.Errorf("%w: notifier_ref requires a notifier name", model.ErrInvalidInput)
	}
	notifier, err := getNotifier(ctx, tx, name)
	if errors.Is(err, model.ErrNotFound) {
		return fmt.Errorf("%w: notifier %q is not registered", model.ErrInvalidInput, name)
	}
	if err != nil {
		return err
	}
	return notifier.ValidateTarget(target)
}

func (s *Store) RetryJob(ctx context.Context, id string) (*model.Job, *model.Batch, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	job, err := getJob(ctx, tx, id)
	if err != nil {
		return nil, nil, err
	}
	if !job.Status.IsTerminal() {
		return nil, nil, fmt.Errorf("%w: cannot retry job in status %q", model.ErrConflict, job.Status)
	}
	job.RetryBase = job.Attempt
	job.ResetForQueue()
	if err := updateJob(ctx, tx, job); err != nil {
		return nil, nil, err
	}
	restored, err := commitQueuedJobs(ctx, tx, job.BatchID)
	if err != nil {
		return nil, nil, err
	}
	return job, restored, nil
}

func commitQueuedJobs(ctx context.Context, tx *sql.Tx, batchID string) (*model.Batch, error) {
	if err := checkNotPurging(ctx, tx, batchID); err != nil {
		return nil, err
	}
	restored, err := scanBatch(tx.QueryRowContext(ctx, `
		UPDATE batches SET archived = 0, archived_at = 0, expires_at = 0, updated_at = ?
		WHERE id = ? AND archived = 1 RETURNING `+batchSelectCols, model.NowUnix(), batchID))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return restored, nil
}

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
		ON CONFLICT(job_id, depends_on_job_id) DO NOTHING`, jobID, dependsOnJobID)
	return err
}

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
