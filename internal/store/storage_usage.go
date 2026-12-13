package store

import (
	"context"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

type StorageJob struct {
	ID, BatchID, Name, WorkDir string
	Status                     model.JobStatus
	Archived                   bool
	IncompleteHistory          bool
	Outputs                    []StorageOutput
}

type StorageOutput struct {
	StorageID, OutputDir string
	ExecutionIDs         []string
}

// StorageJobs lists controller metadata or the outputs associated with one
// worker. Historical attempts own the final location, even after removal.
func (s *Store) StorageJobs(ctx context.Context, node string) ([]StorageJob, error) {
	const meta = `j.id, j.batch_id, j.name, COALESCE(j.work_dir,''), j.status, b.archived`
	const from = ` FROM jobs j JOIN batches b ON b.id = j.batch_id `
	query := "SELECT " + meta + from + "ORDER BY j.id"
	var args []any
	var job StorageJob
	var storageID, dir, execID string

	dest := []any{&job.ID, &job.BatchID, &job.Name, &job.WorkDir, &job.Status, &job.Archived}
	if node != "" {
		// Count all known attempts before filtering by node and removal.
		// A retry can switch nodes, while an active execution has no attempt row yet.
		query = `WITH executions AS (
			SELECT job_id, attempt, assigned_node, storage_id, output_dir, execution_id, output_removed
			FROM job_attempts
			UNION ALL
			SELECT j.id, j.attempt, j.assigned_node, j.storage_id, COALESCE(j.output_dir,''), COALESCE(j.execution_id,''), 0
			FROM jobs j WHERE j.assigned_node <> '' AND NOT EXISTS (
				SELECT 1 FROM job_attempts a WHERE a.job_id = j.id AND a.attempt = j.attempt
			)
		), locations AS (
			SELECT *, COUNT(*) OVER (PARTITION BY job_id) AS known FROM executions
		)
		SELECT ` + meta + `, x.storage_id, x.output_dir, x.execution_id, j.attempt > x.known` + from + `
		JOIN locations x ON x.job_id=j.id
		WHERE x.assigned_node=? AND x.output_removed=0
		ORDER BY j.id, x.storage_id, x.output_dir, x.attempt`
		args = append(args, node)
		dest = append(dest, &storageID, &dir, &execID, &job.IncompleteHistory)
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jobs := []StorageJob{}
	var current *StorageJob
	var output *StorageOutput
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		if current == nil || current.ID != job.ID {
			jobs = append(jobs, job)
			current = &jobs[len(jobs)-1]
			output = nil
		}
		if node == "" {
			continue
		}
		if output == nil || output.StorageID != storageID || output.OutputDir != dir {
			current.Outputs = append(current.Outputs, StorageOutput{StorageID: storageID, OutputDir: dir})
			output = &current.Outputs[len(current.Outputs)-1]
		}
		output.ExecutionIDs = append(output.ExecutionIDs, execID)
	}
	return jobs, rows.Err()
}
