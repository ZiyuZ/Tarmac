package controller

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/results"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

func (c *Controller) resultRow(ctx context.Context, job *model.Job, objective *results.Objective, now int64) (results.Row, error) {
	reports, err := c.store.ListCurrentJobReports(ctx, job.ID, 0, true)
	if err != nil {
		return results.Row{}, err
	}
	// A retry could have started between reading the job and its reports.
	if len(reports) > 0 && reports[0].ExecutionID != job.ExecutionID {
		return results.Row{}, fmt.Errorf("%w: execution changed while reading results, retry the query", model.ErrConflict)
	}
	return results.Summarize(job, reports, objective, now), nil
}

func (c *Controller) batchResults(ctx context.Context, id string, objective *results.Objective) (results.Batch, error) {
	out := results.Batch{BatchID: id, Rows: []results.Row{}, Counts: map[model.JobStatus]int{}}
	if _, err := c.store.GetBatch(ctx, id); err != nil {
		return out, err
	}
	jobs, err := c.store.ListJobs(ctx, store.JobFilter{BatchID: id})
	if err != nil {
		return out, err
	}
	now := model.NowUnix()
	for _, job := range jobs {
		row, err := c.resultRow(ctx, job, objective, now)
		if err != nil {
			return out, err
		}
		out.Rows = append(out.Rows, row)
		out.Counts[job.Status]++
	}
	return out, nil
}

func (c *Controller) handleBatchMetricsSummary(w http.ResponseWriter, r *http.Request) {
	c.writeResults(w, r, true)
}

func (c *Controller) handleResult(w http.ResponseWriter, r *http.Request) {
	c.writeResults(w, r, false)
}

func (c *Controller) writeResults(w http.ResponseWriter, r *http.Request, batchOnly bool) {
	id := r.PathValue("id")
	q := r.URL.Query()
	objective, err := results.ParseObjective(q.Get("objective"), q.Get("goal"))
	if err != nil {
		writeErr(w, err)
		return
	}
	if !batchOnly {
		job, err := c.store.GetJob(r.Context(), id)
		if err == nil {
			row, err := c.resultRow(r.Context(), job, objective, model.NowUnix())
			if err != nil {
				writeErr(w, err)
				return
			}
			if err := objective.ValidateSelection([]results.Row{row}); err != nil {
				writeErr(w, err)
				return
			}
			if q.Get("compact") == "1" {
				row.Compact(objective, false)
			}
			writeJSON(w, http.StatusOK, row)
			return
		}
		if !errors.Is(err, model.ErrNotFound) {
			writeErr(w, err)
			return
		}
	}
	batch, err := c.batchResults(r.Context(), id, objective)
	if err != nil {
		writeErr(w, err)
		return
	}
	if err := objective.ValidateSelection(batch.Rows); err != nil {
		writeErr(w, err)
		return
	}
	if !batchOnly && q.Get("compact") == "1" {
		for i := range batch.Rows {
			batch.Rows[i].Compact(objective, true)
		}
	}
	writeJSON(w, http.StatusOK, batch)
}

func (c *Controller) handleCompare(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	objective, err := results.ParseObjective(q.Get("objective"), q.Get("goal"))
	if err != nil {
		writeErr(w, err)
		return
	}
	ids := q["id"]
	var rows []results.Row
	switch len(ids) {
	case 0:
		writeJSONError(w, http.StatusBadRequest, "supply a batch id or multiple job ids")
		return
	case 1:
		batch, err := c.batchResults(r.Context(), ids[0], objective)
		if err != nil {
			writeErr(w, err)
			return
		}
		rows = batch.Rows
	default:
		now := model.NowUnix()
		seen := map[string]bool{}
		for _, id := range ids {
			if seen[id] {
				writeErr(w, fmt.Errorf("%w: duplicate job id %q", model.ErrInvalidInput, id))
				return
			}
			seen[id] = true
			job, err := c.store.GetJob(r.Context(), id)
			if err != nil {
				writeErr(w, err)
				return
			}
			row, err := c.resultRow(r.Context(), job, objective, now)
			if err != nil {
				writeErr(w, err)
				return
			}
			rows = append(rows, row)
		}
	}
	out, err := results.Compare(rows, q.Get("baseline"))
	if err != nil {
		writeErr(w, err)
		return
	}
	if err := objective.ValidateSelection(rows); err != nil {
		writeErr(w, err)
		return
	}
	if q.Get("compact") == "1" {
		out.Compact(objective, q.Get("baseline") != "")
	}
	writeJSON(w, http.StatusOK, out)
}
