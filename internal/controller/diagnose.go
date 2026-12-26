package controller

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ZiyuZ/Tarmac/internal/logpage"
	"github.com/ZiyuZ/Tarmac/internal/model"
)

type diagnosis struct {
	SyncMode      model.SyncMode           `json:"sync_mode,omitempty"`
	JobID         string                   `json:"job_id"`
	BatchID       string                   `json:"batch_id"`
	Status        model.JobStatus          `json:"status"`
	Attempt       int                      `json:"attempt"`
	ExecutionID   string                   `json:"execution_id,omitempty"`
	At            int64                    `json:"checked_at"`
	Node          string                   `json:"node,omitempty"`
	NodeStatus    model.NodeStatus         `json:"node_status,omitempty"`
	HeartbeatAge  *int64                   `json:"heartbeat_age_sec,omitempty"`
	NodeError     string                   `json:"node_error,omitempty"`
	GPUProbeError string                   `json:"gpu_probe_error,omitempty"`
	Queue         []model.QueueReason      `json:"queue_reasons,omitempty"`
	Progress      *model.JobProgress       `json:"progress,omitempty"`
	ReportAge     *int64                   `json:"report_age_sec,omitempty"`
	ProgressAge   *int64                   `json:"progress_age_sec,omitempty"`
	Activity      *model.ExecutionActivity `json:"activity,omitempty"`
	Observations  []string                 `json:"observations,omitempty"`
	FailureKind   model.FailureKind        `json:"failure_kind,omitempty"`
	Failure       string                   `json:"failure_reason,omitempty"`
	ExitCode      *int                     `json:"exit_code,omitempty"`
	Errors        string                   `json:"recent_errors,omitempty"`
	LogError      string                   `json:"log_error,omitempty"`
}

func ageSec(now, stamp int64) *int64 {
	if stamp <= 0 {
		return nil
	}
	age := max(int64(0), now-stamp)
	return &age
}

func (d *diagnosis) inspect(n *model.Node, j *model.Job) {
	d.NodeStatus = n.Status
	d.NodeError = n.LastError
	d.HeartbeatAge = ageSec(d.At, n.LastSeenAt)
	if j.GPUs > 0 {
		d.GPUProbeError = n.GPUProbeError
	}
	if j.Status != model.JobStatusRunning {
		return
	}
	sample, ok := n.ExecutionActivity[j.ExecutionID]
	if ok {
		d.Activity = &sample
		if sample.VRAMOverLimit != nil && n.GPUProbeError == "" {
			d.Observations = append(d.Observations, "vram_over_limit")
		}
		if d.Progress == nil || sample.ReportAt > d.Progress.UpdatedAt {
			d.ReportAge = ageSec(d.At, sample.ReportAt)
		}
	}
	switch {
	case n.Status != model.NodeStatusOnline:
		d.Observations = append(d.Observations, "node_offline")
	case d.HeartbeatAge == nil || *d.HeartbeatAge >= 15:
		d.Observations = append(d.Observations, "heartbeat_stale")
	case !ok || sample.SampledAt == 0 || d.At-sample.SampledAt >= 15:
		d.Observations = append(d.Observations, "no_fresh_sample")
	case sample.Stopped:
		d.Observations = append(d.Observations, "process_stopped")
	case sample.BlockedSince > 0 && d.At-sample.BlockedSince >= 30:
		d.Observations = append(d.Observations, "kernel_wait")
	}
	if d.Progress.Stalled(d.At) {
		d.Observations = append(d.Observations, "progress_unchanged")
	}
}

func (c *Controller) handleDiagnose(w http.ResponseWriter, r *http.Request) {
	job, err := c.store.GetJob(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	c.attachQueueReasons(job)
	d := diagnosis{
		JobID: job.ID, BatchID: job.BatchID, Status: job.Status,
		Attempt: job.Attempt, ExecutionID: job.ExecutionID, At: model.NowUnix(),
		Node: job.AssignedNode, Queue: job.QueueReasons, Progress: job.Progress,
		FailureKind: job.FailureKind, Failure: job.FailureReason, ExitCode: job.ExitCode,
	}
	if job.SyncSummary != nil {
		d.SyncMode = job.SyncSummary.Mode
	}
	if job.Progress != nil {
		d.ProgressAge = ageSec(d.At, job.Progress.AdvancedAt)
		d.ReportAge = ageSec(d.At, job.Progress.UpdatedAt)
	}
	if !job.Status.IsTerminal() {
		if d.Node == "" && job.NodeReq != "auto" {
			d.Node = job.NodeReq
		}
		if d.Node != "" {
			n, err := c.store.GetNode(r.Context(), d.Node)
			if err == nil {
				c.decorateNode(n)
				d.inspect(n, job)
			} else if !errors.Is(err, model.ErrNotFound) {
				writeErr(w, err)
				return
			}
		}
	} else if job.ExecutionID != "" {
		if job.FailureKind == model.FailureVRAMGuard {
			d.Observations = append(d.Observations, "vram_guard")
		} else if job.Status == model.JobStatusFailed && job.ExitCode != nil && *job.ExitCode == 137 {
			d.Observations = append(d.Observations, "possible_oom_or_sigkill")
		}
	}
	d.Errors, err = c.recentErrors(r.Context(), job)
	if err != nil {
		d.LogError = err.Error()
	}
	writeJSON(w, http.StatusOK, d)
}

// A running job must read the active execution, never an archive or the
// output directory shared with a previous attempt. The other diagnostics
// remain available even when a worker is slow or unreachable.
func (c *Controller) recentErrors(ctx context.Context, job *model.Job) (string, error) {
	if job.ExecutionID == "" {
		return "", nil
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	const maxBytes = 8192
	var read func(logpage.Query) (*model.WorkerLogsResponse, error)
	switch {
	case job.Status == model.JobStatusRunning || job.Status == model.JobStatusCollecting:
		client, ok := c.transport.Client(job.AssignedNode)
		if !ok {
			return "", errors.New("worker unavailable for live logs")
		}
		read = func(q logpage.Query) (*model.WorkerLogsResponse, error) {
			return client.Logs(ctx, job.ExecutionID, q, maxBytes)
		}
	case job.Status.IsTerminal():
		file, err := os.Open(c.logPath(job.ID))
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		defer file.Close()
		stat, err := file.Stat()
		if err != nil {
			return "", err
		}
		read = func(q logpage.Query) (*model.WorkerLogsResponse, error) {
			return q.Read(ctx, file, maxBytes, stat.Size(), true)
		}
	default:
		return "", nil
	}

	// A long first match can occupy a page by itself. Continue to the newest
	// matches, bounding the retained suffix and keeping UTF-8 boundaries.
	tail := int64(5)
	q := logpage.Query{Level: "ERROR", Tail: &tail}
	var text string
	for pages := int64(1); ; pages++ {
		page, err := read(q)
		if err != nil {
			return "", err
		}
		text += page.Data
		if len(text) > maxBytes {
			text = text[len(text)-maxBytes:]
			for len(text) > 0 && !utf8.RuneStart(text[0]) {
				text = text[1:]
			}
		}
		if page.EOF || page.NextOffset <= q.Offset {
			break
		}
		// Do not follow a continuously growing log. One page per requested
		// line is sufficient even when each match is longer than maxBytes.
		if !job.Status.IsTerminal() && (pages >= tail || strings.Count(text, "\n") >= int(tail) || (pages == 1 && page.Data == "")) {
			break
		}
		q.Offset, q.Tail = page.NextOffset, nil
	}
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.Join(lines[max(0, len(lines)-int(tail)):], "\n"), nil
}
