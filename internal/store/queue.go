package store

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

type QueueMove struct {
	JobID, BatchID string
	WithinBatch    bool
	Action         string
	Position       int
}

type QueueResult struct {
	JobIDs   []string
	Position int
	Priority int
	Changes  map[string]int
}

type queueItem struct {
	id, batch string
	priority  int
	created   int64
}

const jobOrder = " ORDER BY priority DESC, created_at ASC, id ASC"

func (s *Store) SchedulingSnapshot(ctx context.Context) (queued, related []*model.Job, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	queued, err = listJobs(ctx, tx, JobFilter{Status: model.JobStatusQueued})
	if err != nil || len(queued) == 0 {
		return nil, nil, err
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT id, status, assigned_node, assigned_gpus_json, sync_summary_json
		FROM jobs WHERE status IN ('syncing', 'running', 'collecting')
		UNION ALL
		SELECT id, status, '', '[]', '' FROM jobs WHERE id IN (
			SELECT d.depends_on_job_id FROM jobs q
			CROSS JOIN job_deps d ON d.job_id = q.id
			WHERE q.status = 'queued'
		) AND status NOT IN ('queued', 'syncing', 'running', 'collecting')`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	for rows.Next() {
		j := new(model.Job)
		var devices, summary string
		if err := rows.Scan(&j.ID, &j.Status, &j.AssignedNode, &devices, &summary); err != nil {
			return nil, nil, err
		}
		if err := json.Unmarshal([]byte(devices), &j.AssignedGPUs); err != nil {
			return nil, nil, err
		}
		if summary != "" {
			if err := json.Unmarshal([]byte(summary), &j.SyncSummary); err != nil {
				return nil, nil, err
			}
		}
		related = append(related, j)
	}
	return queued, related, rows.Err()
}

func (s *Store) SetQueuedPriority(ctx context.Context, id string, priority int) (*model.Job, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	job, err := getJob(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if !job.AwaitingDispatch() {
		return nil, fmt.Errorf("%w: job is no longer awaiting dispatch", model.ErrConflict)
	}
	job.Priority, job.UpdatedAt = priority, model.NowUnix()
	if _, err := tx.ExecContext(ctx, `UPDATE jobs SET priority = ?, updated_at = ? WHERE id = ?`,
		priority, job.UpdatedAt, id); err != nil {
		return nil, err
	}
	return job, tx.Commit()
}

func (s *Store) ReorderQueue(ctx context.Context, move QueueMove) (*QueueResult, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT id, batch_id, priority, created_at FROM jobs
		WHERE status = 'queued' AND execution_id = ''`+jobOrder)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var queue []queueItem
	for rows.Next() {
		var item queueItem
		if err := rows.Scan(&item.id, &item.batch, &item.priority, &item.created); err != nil {
			return nil, err
		}
		queue = append(queue, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	ordered, pos, count, err := move.apply(queue)
	if err != nil {
		return nil, err
	}
	result := &QueueResult{Position: pos, Changes: make(map[string]int)}
	for _, item := range ordered[pos : pos+count] {
		result.JobIDs = append(result.JobIDs, item.id)
	}
	priorities := move.priorities(queue, ordered)
	result.Priority = priorities[pos]
	now := model.NowUnix()
	for i, item := range ordered {
		if priorities[i] == item.priority {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE jobs SET priority = ?, updated_at = ? WHERE id = ?`,
			priorities[i], now, item.id); err != nil {
			return nil, err
		}
		result.Changes[item.id] = priorities[i]
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return result, nil
}

func (m QueueMove) priorities(queue, ordered []queueItem) []int {
	ranks := make([]int, len(queue))
	for i := range ranks {
		if !m.WithinBatch && (m.Action == "front" || m.Action == "back") {
			ranks[i] = ordered[i].priority
		} else {
			ranks[i] = queue[i].priority
		}
	}
	back := m.Action == "back" || m.Action == "down"
	for j := 1; j < len(ordered); j++ {
		i := len(ordered) - j
		if back {
			i = j
		}
		a, b := ordered[i-1], ordered[i]
		if ranks[i-1] > ranks[i] {
			continue
		}
		gap := 0
		if a.created > b.created || (a.created == b.created && a.id > b.id) {
			gap = 1
		}
		if back {
			if ranks[i-1] < math.MinInt+gap {
				return compactRanks(ranks)
			}
			ranks[i] = ranks[i-1] - gap
		} else {
			if ranks[i] > math.MaxInt-gap {
				return compactRanks(ranks)
			}
			ranks[i-1] = ranks[i] + gap
		}
	}
	return ranks
}

func compactRanks(ranks []int) []int {
	for i := range ranks {
		ranks[i] = len(ranks) - i
	}
	return ranks
}

func targetSlot(action string, pos, current, size int) (int, error) {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "front":
		return 0, nil
	case "back":
		return size - 1, nil
	case "up":
		return max(current-1, 0), nil
	case "down":
		return min(current+1, size-1), nil
	case "position":
		return min(max(pos, 0), size-1), nil
	default:
		return 0, fmt.Errorf("%w: action must be front, back, up, down or position", model.ErrInvalidInput)
	}
}

func (m QueueMove) apply(queue []queueItem) ([]queueItem, int, int, error) {
	if m.BatchID != "" {
		var selected, rest []queueItem
		for _, item := range queue {
			if item.batch == m.BatchID {
				selected = append(selected, item)
			} else {
				rest = append(rest, item)
			}
		}
		if len(selected) == 0 {
			return nil, 0, 0, fmt.Errorf("%w: batch has no jobs awaiting dispatch", model.ErrConflict)
		}
		switch m.Action {
		case "front":
			return append(selected, rest...), 0, len(selected), nil
		case "back":
			return append(rest, selected...), len(rest), len(selected), nil
		default:
			return nil, 0, 0, fmt.Errorf("%w: batch action must be front or back", model.ErrInvalidInput)
		}
	}

	current := slices.IndexFunc(queue, func(item queueItem) bool { return item.id == m.JobID })
	if current < 0 {
		return nil, 0, 0, fmt.Errorf("%w: job is no longer awaiting dispatch", model.ErrConflict)
	}
	var slots []int
	from := 0
	for i := range queue {
		if !m.WithinBatch || queue[i].batch == queue[current].batch {
			if i == current {
				from = len(slots)
			}
			slots = append(slots, i)
		}
	}
	to, err := targetSlot(m.Action, m.Position, from, len(slots))
	if err != nil {
		return nil, 0, 0, err
	}
	ordered := slices.Clone(queue)
	step := 1
	if to < from {
		step = -1
	}
	for i := from; i != to; i += step {
		ordered[slots[i]] = queue[slots[i+step]]
	}
	ordered[slots[to]] = queue[current]
	return ordered, slots[to], 1, nil
}
