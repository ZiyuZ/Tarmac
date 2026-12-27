package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

type batchOptions struct {
	TTLSec            int64                    `json:"ttl_sec"`
	BatchID           string                   `json:"batch_id"`
	ProjectDir        string                   `json:"project_dir"`
	OnFailure         model.BatchFailurePolicy `json:"on_failure"`
	NotifyOn          model.NotifyPolicy       `json:"notify_on"`
	NotifierRef       string                   `json:"notifier_ref"`
	NotifyDebounceSec int                      `json:"notify_debounce_sec"`
}

type createJobRequest struct {
	model.JobOptions
	Name     string `json:"name"`
	Priority *int   `json:"priority"`
}

type submitBatchRequest struct {
	batchOptions
	Priority *int               `json:"priority"`
	Jobs     []createJobRequest `json:"jobs"`
}

func (c *Controller) handleCreateJob(w http.ResponseWriter, r *http.Request) {
	var req struct {
		batchOptions
		createJobRequest
	}
	if err := decodeRequest(r.Body, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	// project_dir is the creation default. Only an explicit work_dir
	// overrides the stored project on a single-job append.
	if req.ProjectDir == "" && req.WorkDir != nil {
		req.ProjectDir = *req.WorkDir
	}
	var batchPriority int
	if req.Priority != nil {
		batchPriority = *req.Priority
	}
	jobs, err := c.submitJobs(r.Context(), req.batchOptions, batchPriority, []createJobRequest{req.createJobRequest})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, jobs[0])
}

func (c *Controller) handleSubmitBatch(w http.ResponseWriter, r *http.Request) {
	var req submitBatchRequest
	if err := decodeRequest(r.Body, &req); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	// An explicit project or priority in a batch file applies to its rows
	// without changing the stored defaults for subsequent submissions.
	if req.ProjectDir != "" {
		for i := range req.Jobs {
			if req.Jobs[i].WorkDir == nil {
				req.Jobs[i].WorkDir = &req.ProjectDir
			}
		}
	}
	var batchPriority int
	if req.Priority != nil {
		batchPriority = *req.Priority
		for i := range req.Jobs {
			if req.Jobs[i].Priority == nil {
				req.Jobs[i].Priority = req.Priority
			}
		}
	}
	jobs, err := c.submitJobs(r.Context(), req.batchOptions, batchPriority, req.Jobs)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"batch_id": jobs[0].BatchID, "jobs": jobs})
}

func (c *Controller) submitJobs(ctx context.Context, opts batchOptions, batchPriority int, requests []createJobRequest) ([]*model.Job, error) {
	settings := c.getSettings()
	if opts.BatchID == "" {
		opts.BatchID = "b-" + randomHex(4)
	}
	if !model.ValidPathComponent(opts.BatchID) {
		return nil, fmt.Errorf("%w: batch ID must be a single directory name", model.ErrInvalidInput)
	}
	if opts.OnFailure == "" {
		opts.OnFailure = model.BatchFailurePolicy(settings.DefaultOnFailure)
	}
	if opts.NotifyOn == "" {
		opts.NotifyOn = model.NotifyPolicy(settings.DefaultNotifyOn)
	}
	if !isValidOnFailure(string(opts.OnFailure)) {
		return nil, fmt.Errorf("%w: on_failure must be continue or stop_batch", model.ErrInvalidInput)
	}
	if opts.NotifyDebounceSec < 0 || opts.NotifyDebounceSec > 600 {
		return nil, fmt.Errorf("%w: notify_debounce_sec must be between 0 and 600", model.ErrInvalidInput)
	}
	if !isValidNotifyOn(string(opts.NotifyOn)) {
		return nil, fmt.Errorf("%w: notify_on must be smart, batch_only, every_job, failure_only, or none", model.ErrInvalidInput)
	}
	if opts.NotifyDebounceSec == 0 {
		opts.NotifyDebounceSec = settings.DefaultNotifyDebounceSec
	}
	projectDir, err := model.SourceDir(opts.ProjectDir)
	if err != nil {
		return nil, err
	}
	batch := &model.Batch{
		ID: opts.BatchID, ProjectDir: projectDir, Priority: batchPriority, TTLSec: opts.TTLSec,
		OnFailure: opts.OnFailure, NotifyOn: opts.NotifyOn,
		NotifierRef: opts.NotifierRef, NotifyDebounceSec: opts.NotifyDebounceSec,
	}
	jobs := make([]*model.Job, 0, len(requests))
	submissions := make([]store.JobSubmission, 0, len(requests))
	for _, req := range requests {
		if req.Name == "" {
			req.Name = "job-" + randomHex(3)
		}
		if !model.ValidPathComponent(req.Name) {
			return nil, fmt.Errorf("%w: job name must be a single directory name", model.ErrInvalidInput)
		}
		var priority int
		if req.Priority != nil {
			priority = *req.Priority
		}
		job := &model.Job{ID: "j-" + randomHex(6), BatchID: batch.ID, Name: req.Name, Priority: priority, MaxRetries: settings.DefaultMaxRetries}
		jobs = append(jobs, job)
		submissions = append(submissions, store.JobSubmission{Job: job, Options: req.JobOptions, InheritPriority: req.Priority == nil})
	}
	restored, err := c.store.SubmitJobs(ctx, batch, submissions)
	if err != nil {
		return nil, err
	}
	c.publishQueuedJobs(restored, jobs...)
	return jobs, nil
}

func (c *Controller) publishQueuedJobs(restored *model.Batch, jobs ...*model.Job) {
	if restored != nil {
		c.events.Publish("batch_updated", restored)
	}
	for _, job := range jobs {
		c.publishJob(job)
	}
}

func (c *Controller) handleListJobs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if mode := q.Get("archive"); mode != "" {
		search := store.ArchiveSearch{Query: q.Get("q"), Labels: q["label"]}
		var result any
		var err error
		switch mode {
		case "counts":
			result, err = c.store.ArchiveCounts(r.Context(), search)
		case "selection", "palette":
			result, err = c.store.ArchiveEntries(r.Context(), search, mode == "palette")
		case "page":
			offset, parseErr := strconv.Atoi(q.Get("offset"))
			if parseErr != nil || offset < 0 || q.Get("batch_id") == "" {
				writeJSONError(w, http.StatusBadRequest, "expected a batch_id and non-negative offset")
				return
			}
			result, err = c.store.ArchivePage(r.Context(), search, q.Get("batch_id"), model.JobStatus(q.Get("status")), offset)
		default:
			writeJSONError(w, http.StatusBadRequest, "unknown archive view")
			return
		}
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, result)
		return
	}
	filter := store.JobFilter{
		BatchID: q.Get("batch_id"),
		Status:  model.JobStatus(q.Get("status")),
	}
	if raw := q.Get("archived"); raw != "" {
		archived, err := strconv.ParseBool(raw)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, "archived must be a boolean")
			return
		}
		filter.Archived = &archived
	}
	jobs, err := c.store.ListJobs(r.Context(), filter)
	if err != nil {
		writeErr(w, err)
		return
	}
	if jobs == nil {
		jobs = []*model.Job{}
	}
	c.attachQueueReasons(jobs...)
	writeJSON(w, http.StatusOK, jobs)
}

func (c *Controller) handleGetJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	job, err := c.store.GetJob(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	c.attachQueueReasons(job)
	if r.URL.Query().Get("compact") == "1" {
		type compactJob struct {
			*model.Job
			Command any `json:"command,omitempty"`
			Env     any `json:"env,omitempty"`
		}
		writeJSON(w, http.StatusOK, compactJob{Job: job})
		return
	}
	writeJSON(w, http.StatusOK, job)
}

type cancelOutcome int

const (
	cancelAlreadyTerminal cancelOutcome = iota
	cancelCancelled
	cancelCancelling
	cancelCollecting
)

type cancelRequest struct {
	Source         string `json:"source"`
	AcknowledgedBy string `json:"acknowledged_by"`
}

func decodeCancelRequest(r *http.Request, dst any, req *cancelRequest) error {
	if r.ContentLength != 0 {
		if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
			return err
		}
	}
	if req.Source != "" && (req.Source != "web" || req.AcknowledgedBy != "") {
		return errors.New("source must be web and cannot be combined with acknowledged_by")
	}
	return nil
}

func (c *Controller) cancelSingleJob(ctx context.Context, id string, batch *model.Batch, source, acknowledgedBy string) (*model.Job, cancelOutcome, int, error) {
	lock := c.dispatchLock(id)
	lock.Lock()
	defer lock.Unlock()
	job, err := c.store.GetJob(ctx, id)
	if err != nil {
		return nil, cancelAlreadyTerminal, 0, err
	}
	if job.Status.IsTerminal() {
		return job, cancelAlreadyTerminal, http.StatusOK, nil
	}
	if job.Status == model.JobStatusCollecting {
		if c.clearRestart(job.ID) {
			c.publishJob(job)
		}
		return job, cancelCollecting, http.StatusConflict, nil
	}
	clearedRestart := c.clearRestart(job.ID)
	settings := c.getSettings()
	// Only record a new suppression so a failed duplicate request cannot
	// roll back a cancellation already accepted by the worker.
	silent := !job.SilentCancel && source == "web" && !settings.NotifyOnWebCancel
	if name, target := model.ParseNotifierRef(acknowledgedBy); name != "" && target != "" && !job.SilentCancel {
		if batch == nil {
			batch, err = c.store.GetBatch(ctx, job.BatchID)
			if err != nil {
				return nil, cancelAlreadyTerminal, 0, err
			}
		}
		receiver, destination := model.ParseNotifierRef(batch.NotifierRef)
		silent = name == receiver && target == destination
	}
	// A queued job with an execution ID may already be running on the worker.
	if job.AwaitingDispatch() || job.Status == model.JobStatusSyncing {
		job.SilentCancel = job.SilentCancel || silent
		job.Status = model.JobStatusCancelled
		job.FinishedAt = model.NowUnix()
		if err := c.store.UpdateJob(ctx, job); err != nil {
			return nil, cancelAlreadyTerminal, 0, err
		}
		c.publishJob(job)
		c.handleJobTerminal(ctx, job)
		return job, cancelCancelled, http.StatusOK, nil
	}
	client, ok := c.transport.Client(job.AssignedNode)
	if !ok || job.ExecutionID == "" {
		return job, cancelAlreadyTerminal, http.StatusServiceUnavailable, errors.New("worker unavailable")
	}
	if silent {
		if err := c.store.SetSilentCancel(ctx, job, true); err != nil {
			return nil, cancelAlreadyTerminal, 0, err
		}
	}
	if err := client.Cancel(ctx, job.ExecutionID, settings.CancelGraceSeconds); err != nil {
		if silent {
			_ = c.store.SetSilentCancel(context.WithoutCancel(ctx), job, false)
		}
		return job, cancelAlreadyTerminal, http.StatusBadGateway, err
	}
	if clearedRestart {
		c.publishJob(job)
	}
	return job, cancelCancelling, http.StatusAccepted, nil
}

func (c *Controller) handleCancelJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var request cancelRequest
	if err := decodeCancelRequest(r, &request, &request); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	job, outcome, code, err := c.cancelSingleJob(r.Context(), id, nil, request.Source, request.AcknowledgedBy)
	if err != nil {
		if code != 0 {
			writeJSONError(w, code, err.Error())
		} else {
			writeErr(w, err)
		}
		return
	}
	switch outcome {
	case cancelCancelling:
		writeJSON(w, http.StatusAccepted, map[string]string{"id": job.ID, "job_id": job.ID, "status": "cancelling"})
	case cancelCollecting:
		writeJSONError(w, http.StatusConflict, "job is already collecting outputs")
	default:
		writeJSON(w, http.StatusOK, job)
	}
}

func (c *Controller) handleCancelBatch(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var request struct {
		cancelRequest
		Archive bool `json:"archive"`
	}
	if err := decodeCancelRequest(r, &request, &request.cancelRequest); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	batch, err := c.store.GetBatch(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	jobs, err := c.store.ListJobs(r.Context(), store.JobFilter{BatchID: id})
	if err != nil {
		writeErr(w, err)
		return
	}
	// Cancel queued and syncing jobs before running ones so stopping a running
	// job cannot free a slot and dispatch another job from the same batch.
	var firstWave, secondWave []*model.Job
	for _, j := range jobs {
		if j.Status.IsTerminal() {
			continue
		}
		if j.AwaitingDispatch() || j.Status == model.JobStatusSyncing {
			firstWave = append(firstWave, j)
		} else {
			secondWave = append(secondWave, j)
		}
	}
	resp := model.CancelBatchResponse{BatchID: id}
	for _, wave := range [][]*model.Job{firstWave, secondWave} {
		for _, j := range wave {
			_, outcome, _, err := c.cancelSingleJob(r.Context(), j.ID, batch, request.Source, request.AcknowledgedBy)
			if err != nil {
				resp.Errors = append(resp.Errors, fmt.Sprintf("%s: %v", j.Name, err))
				continue
			}
			switch outcome {
			case cancelCancelled:
				resp.Cancelled++
			case cancelCancelling:
				resp.Cancelling++
			case cancelCollecting:
				resp.Collecting++
			}
		}
	}
	if latest, err := c.store.GetBatch(r.Context(), id); err == nil && latest.Archived {
		resp.Archived = true
	} else if request.Archive && resp.Cancelling == 0 && resp.Collecting == 0 && len(resp.Errors) == 0 {
		if archived, err := c.archiveCompletedBatches(r.Context(), []string{id}, nil); err != nil {
			resp.Errors = append(resp.Errors, fmt.Sprintf("archive: %v", err))
		} else if len(archived) == 1 {
			resp.Archived = true
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (c *Controller) handleRetryJob(w http.ResponseWriter, r *http.Request) {
	// Serialize requeue and event publication with edits and placement.
	c.queueMu.Lock()
	job, restored, err := c.store.RetryJob(r.Context(), r.PathValue("id"))
	if err == nil {
		c.publishQueuedJobs(restored, job)
	}
	c.queueMu.Unlock()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (c *Controller) handlePriorityJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Priority int `json:"priority"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	c.queueMu.Lock()
	job, err := c.store.SetQueuedPriority(r.Context(), id, body.Priority)
	if err == nil {
		c.queueRevision++
		c.events.Publish("queue_reordered", map[string]int{id: body.Priority})
	}
	c.queueMu.Unlock()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}
