package store

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// Absent fields are unchanged. An empty map or slice clears the corresponding field.
type JobEdit struct {
	ExpectedStatus   model.JobStatus `json:"expected_status"`
	ExpectedRevision int             `json:"expected_revision"`
	ExpectedAttempt  *int            `json:"expected_attempt"`
	model.JobOptions
}

func (edit JobEdit) apply(job *model.Job) error {
	if edit.ExpectedRevision < 1 || edit.ExpectedAttempt == nil || *edit.ExpectedAttempt < 0 {
		return fmt.Errorf("%w: expected_revision and expected_attempt are required", model.ErrInvalidInput)
	}
	pending := job.Status == model.JobStatusQueued && job.ExecutionID == "" && job.AssignedNode == ""
	if !pending && job.Status != model.JobStatusFailed {
		return fmt.Errorf("%w: only failed jobs or jobs awaiting dispatch can be edited", model.ErrConflict)
	}
	// Retrying changes failed to queued before either counter advances.
	if job.ConfigRevision != edit.ExpectedRevision || job.Attempt != *edit.ExpectedAttempt ||
		(edit.ExpectedStatus != "" && edit.ExpectedStatus != job.Status) {
		return fmt.Errorf("%w: job changed, reload before editing", model.ErrConflict)
	}
	if edit.Empty() {
		return fmt.Errorf("%w: no editable fields supplied", model.ErrInvalidInput)
	}
	if err := edit.Apply(job); err != nil {
		return err
	}
	return job.Config().Validate()
}

func (s *Store) EditJob(ctx context.Context, id string, edit JobEdit) (*model.Job, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	job, err := getJob(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if err := checkNotPurging(ctx, tx, job.BatchID); err != nil {
		return nil, err
	}
	before := job.Config()
	if err := edit.apply(job); err != nil {
		return nil, err
	}
	if edit.DependsOn != nil {
		// Resolve through the same DAG checks as submission. Roll back the old
		// edges on any failure, including a no-op replacement of an equivalent set.
		if _, err := tx.ExecContext(ctx, `DELETE FROM job_deps WHERE job_id=?`, id); err != nil {
			return nil, err
		}
		if err := insertDependencies(ctx, tx, job); err != nil {
			return nil, err
		}
		if err := checkNotPurging(ctx, tx, job.BatchID); err != nil {
			return nil, err
		}
		slices.Sort(job.DependsOn)
	}
	if job.CleanWorkspace != before.CleanWorkspace {
		job.WorkspaceCleaned = false
	}
	if before.Equal(job.Config()) {
		return job, nil
	}
	if err := snapshotJobConfig(ctx, tx, job, before); err != nil {
		return nil, err
	}
	cmd, err := json.Marshal(job.Command)
	if err != nil {
		return nil, err
	}
	env, err := json.Marshal(job.Env)
	if err != nil {
		return nil, err
	}
	tags, err := json.Marshal(job.RequireTags)
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE jobs SET command_json=?,env_json=?,node_req=?,require_tags_json=?,gpus=?,
		min_vram_mb=?,min_disk_gb=?,max_retries=?,work_dir=?,clean_workspace=?,workspace_cleaned=?,inject_python=?,
		collect_glob=?,config_revision=?,updated_at=? WHERE id=?`,
		string(cmd), string(env), job.NodeReq, string(tags), job.GPUs, job.MinVRAMMB, job.MinDiskGB, job.MaxRetries,
		job.WorkDir, job.CleanWorkspace, job.WorkspaceCleaned, job.InjectPython, job.CollectGlob, job.ConfigRevision, job.UpdatedAt, job.ID)
	if err != nil {
		return nil, err
	}
	return job, tx.Commit()
}

// A purge can remove upstream references from a terminal job. Record that
// change just like an explicit edit so prior attempts keep their original DAG.
func snapshotJobConfig(ctx context.Context, tx executor, job *model.Job, before model.JobConfig) error {
	snapshot, err := json.Marshal(before)
	if err != nil {
		return err
	}
	job.UpdatedAt = model.NowUnix()
	if _, err := tx.ExecContext(ctx, `INSERT INTO job_revisions(job_id, revision, changed_at, config_json) VALUES(?,?,?,?)`,
		job.ID, job.ConfigRevision, job.UpdatedAt, string(snapshot)); err != nil {
		return err
	}
	job.ConfigRevision++
	return nil
}

// Read the live row, superseded revisions and their executions in one consistent snapshot.
func (s *Store) ListJobRevisions(ctx context.Context, id string) ([]model.JobRevision, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	job, err := getJob(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT revision, changed_at, config_json FROM job_revisions WHERE job_id=? ORDER BY revision`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	created := job.CreatedAt
	var history []model.JobRevision
	for rows.Next() {
		rev := model.JobRevision{CreatedAt: created, Attempts: []int{}}
		var config string
		if err := rows.Scan(&rev.Revision, &created, &config); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(config), &rev.Config); err != nil {
			return nil, err
		}
		history = append(history, rev)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	history = append(history, model.JobRevision{Revision: job.ConfigRevision, CreatedAt: created, Config: job.Config(), Attempts: []int{}})
	attempts, err := tx.QueryContext(ctx, `SELECT config_revision, attempt FROM job_attempts WHERE job_id=? ORDER BY attempt`, id)
	if err != nil {
		return nil, err
	}
	defer attempts.Close()
	for attempts.Next() {
		var rev, n int
		if err := attempts.Scan(&rev, &n); err != nil {
			return nil, err
		}
		if rev < 1 || rev > len(history) || history[rev-1].Revision != rev {
			return nil, fmt.Errorf("job %s missing revision %d for attempt %d", id, rev, n)
		}
		h := &history[rev-1]
		h.Attempts = append(h.Attempts, n)
	}
	if err := attempts.Err(); err != nil {
		return nil, err
	}
	if job.ExecutionID != "" && job.Attempt > 0 && !job.Status.IsTerminal() {
		current := &history[len(history)-1]
		current.Attempts = append(current.Attempts, job.Attempt)
	}
	slices.Reverse(history)
	return history, nil
}
