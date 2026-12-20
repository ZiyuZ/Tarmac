package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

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
