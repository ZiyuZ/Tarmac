package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"text/template"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

// JobSummary is shared by callbacks and stored delivery receipts. Batch
// deduplication uses the ID, status, attempt and execution ID, even when zero.
type JobSummary struct {
	BatchID         string            `json:"batch_id,omitempty"` // Included in a multi-batch digest.
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	Status          model.JobStatus   `json:"status"`
	Attempt         int               `json:"attempt"`
	ExecutionID     string            `json:"execution_id"`
	AssignedNode    string            `json:"assigned_node,omitempty"`
	ExitCode        *int              `json:"exit_code,omitempty"`
	FailureKind     model.FailureKind `json:"failure_kind,omitempty"`
	WriteRestricted bool              `json:"write_restricted,omitempty"`
}

func summarize(job *model.Job) JobSummary {
	s := JobSummary{
		ID: job.ID, Name: job.Name, Status: job.Status, Attempt: job.Attempt,
		ExecutionID: job.ExecutionID, AssignedNode: job.AssignedNode,
		FailureKind:     job.FailureKind,
		WriteRestricted: job.Status == model.JobStatusFailed && job.FailureKind == model.FailureWriteRestriction,
	}
	if job.ExitCode != nil {
		s.ExitCode = new(*job.ExitCode)
	}
	return s
}

// Payload is the structured notification payload delivered to webhooks and templates.
type Payload struct {
	EventType      string       `json:"event_type"` // "failure_batch" | "batch_summary" | "job_done" | "digest" | "test"
	BatchID        string       `json:"batch_id"`
	BatchComplete  bool         `json:"batch_complete,omitempty"`
	Target         string       `json:"target,omitempty"`
	Message        string       `json:"message"`
	Jobs           []JobSummary `json:"jobs"`
	FailedCount    int          `json:"failed_count"`
	SucceededCount int          `json:"succeeded_count"`
	Timestamp      int64        `json:"timestamp"`
}

type batchPending struct {
	timer      *time.Timer
	failedJobs map[string]JobSummary
}

// Engine evaluates notification policies, coalesces smart alerts, and delivers notifications.
type Engine struct {
	store      *store.Store
	httpClient *http.Client

	outbox     chan delivery
	ttlSeconds atomic.Int64
	mu         sync.Mutex
	pending    map[string]*batchPending
	deliveries map[string]chan struct{}
}

// NewEngine creates a new notification Engine.
func NewEngine(st *store.Store, httpClient *http.Client) *Engine {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	e := &Engine{
		store:      st,
		httpClient: httpClient,
		outbox:     make(chan delivery, 64),
		pending:    make(map[string]*batchPending),
		deliveries: make(map[string]chan struct{}),
	}
	e.SetTTLMinutes(DefaultTTLMinutes)
	return e
}

// Close cancels all pending debounce timers.
func (e *Engine) Close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, p := range e.pending {
		if p.timer != nil {
			p.timer.Stop()
		}
	}
	e.pending = make(map[string]*batchPending)
}

// Serialize receipt checks and delivery for one batch, including smart timers.
// Other batches can still deliver while a slow receiver is in flight.
func (e *Engine) lockBatch(ctx context.Context, id string) func() {
	for {
		e.mu.Lock()
		done := e.deliveries[id]
		if done == nil {
			e.deliveries[id] = make(chan struct{})
			e.mu.Unlock()
			return func() {
				e.mu.Lock()
				close(e.deliveries[id])
				delete(e.deliveries, id)
				e.mu.Unlock()
			}
		}
		e.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil
		case <-done:
		}
	}
}

// OnJobTerminal evaluates a final attempt after automatic retries are exhausted.
func (e *Engine) OnJobTerminal(ctx context.Context, job *model.Job) {
	if job == nil || !job.Status.IsTerminal() {
		return
	}
	release := e.lockBatch(ctx, job.BatchID)
	if release == nil {
		return
	}
	defer release()
	batch, err := e.store.GetBatch(ctx, job.BatchID)
	if err != nil || batch.PurgePending || batch.NotifierRef == "" || batch.NotifyOn == model.NotifyNone {
		return
	}
	jobs, err := e.store.UnreportedJobs(ctx, batch.ID)
	if err != nil || len(jobs) == 0 {
		return
	}
	var current *model.Job
	complete := true
	for _, j := range jobs {
		if !j.Status.IsTerminal() {
			complete = false
		}
		if j.ID == job.ID && j.Attempt == job.Attempt && j.ExecutionID == job.ExecutionID && j.Status == job.Status {
			current = j
		}
	}
	switch batch.NotifyOn {
	case model.NotifyEveryJob, model.NotifyFailureOnly:
		if current == nil || (batch.NotifyOn == model.NotifyFailureOnly && current.Status != model.JobStatusFailed) {
			return
		}
		// Concurrent last completions may all be terminal in SQLite. Only the
		// last callback without a receipt carries the batch completion marker.
		last := batch.NotifyOn == model.NotifyEveryJob && complete && len(jobs) == 1
		e.sendJob(ctx, batch, current, last)
	case model.NotifySmart, model.NotifyBatchOnly:
		if !complete {
			if batch.NotifyOn == model.NotifySmart && current != nil && current.Status == model.JobStatusFailed {
				e.scheduleSmartFailure(batch, current)
			}
			return
		}
		e.cancelPending(batch.ID)
		e.sendBatch(ctx, batch, "batch_summary", jobs)
	}
}

func (e *Engine) sendJob(ctx context.Context, batch *model.Batch, job *model.Job, last bool) {
	msg := fmt.Sprintf("Job %s (%s)", job.Name, job.ID)
	if job.Attempt > 1 {
		msg += fmt.Sprintf(" attempt %d", job.Attempt)
	}
	summary := summarize(job)
	if job.Status == model.JobStatusFailed {
		msg += " failed"
		if job.ExitCode != nil {
			msg += fmt.Sprintf(" (exit code %d)", *job.ExitCode)
		}
	} else {
		msg += fmt.Sprintf(" finished: %s", job.Status)
	}
	if last {
		msg += fmt.Sprintf(". Batch %s complete.", batch.ID)
	}
	e.send(ctx, batch, Payload{
		EventType:     "job_done",
		Jobs:          []JobSummary{summary},
		Timestamp:     job.FinishedAt,
		Message:       msg,
		BatchComplete: last,
	})
}

func (e *Engine) cancelPending(batchID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if p, ok := e.pending[batchID]; ok {
		if p.timer != nil {
			p.timer.Stop()
		}
		delete(e.pending, batchID)
	}
}

func (e *Engine) scheduleSmartFailure(batch *model.Batch, job *model.Job) {
	debounce := time.Duration(batch.NotifyDebounceSec) * time.Second
	if debounce <= 0 {
		debounce = 30 * time.Second
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	p, ok := e.pending[batch.ID]
	if !ok {
		p = &batchPending{
			failedJobs: make(map[string]JobSummary),
		}
		p.timer = time.AfterFunc(debounce, func() {
			e.flushSmartFailure(batch.ID)
		})
		e.pending[batch.ID] = p
	}
	p.failedJobs[job.ID] = summarize(job)
}

func (e *Engine) flushSmartFailure(batchID string) {
	e.mu.Lock()
	p, ok := e.pending[batchID]
	if ok {
		delete(e.pending, batchID)
	}
	e.mu.Unlock()

	if !ok || len(p.failedJobs) == 0 {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	release := e.lockBatch(ctx, batchID)
	if release == nil {
		return
	}
	defer release()
	batch, err := e.store.GetBatch(ctx, batchID)
	if err != nil || batch.PurgePending || batch.NotifyOn != model.NotifySmart || batch.NotifierRef == "" {
		return
	}
	jobs, err := e.store.UnreportedJobs(ctx, batchID)
	if err != nil {
		return
	}
	var failed []*model.Job
	for _, j := range jobs {
		pending, ok := p.failedJobs[j.ID]
		if ok && j.Status == model.JobStatusFailed && j.Attempt == pending.Attempt && j.ExecutionID == pending.ExecutionID {
			failed = append(failed, j)
		}
	}
	if len(failed) > 0 {
		e.sendBatch(ctx, batch, "failure_batch", failed)
	}
}

func (e *Engine) sendBatch(ctx context.Context, batch *model.Batch, event string, jobs []*model.Job) {
	p := Payload{EventType: event, BatchComplete: event == "batch_summary"}
	for _, j := range jobs {
		p.Jobs = append(p.Jobs, summarize(j))
		p.Timestamp = max(p.Timestamp, j.FinishedAt)
	}
	e.send(ctx, batch, p)
}

func (e *Engine) send(ctx context.Context, batch *model.Batch, p Payload) {
	name, target := model.ParseNotifierRef(batch.NotifierRef)
	p.Target, p.BatchID = target, batch.ID
	if now := model.NowUnix(); p.Timestamp <= 0 || p.Timestamp > now {
		p.Timestamp = now
	}
	p.countJobs()
	if p.EventType == "batch_summary" {
		p.Message = fmt.Sprintf("Batch %s complete. New results: %d succeeded, %d failed/blocked, %d cancelled.", batch.ID, p.SucceededCount, p.FailedCount, len(p.Jobs)-p.SucceededCount-p.FailedCount)
		if len(p.Jobs) == 1 && p.Jobs[0].Attempt > 1 {
			p.Message += fmt.Sprintf(" Job %s attempt %d.", p.Jobs[0].ID, p.Jobs[0].Attempt)
		}
	} else if p.EventType == "failure_batch" {
		p.Message = fmt.Sprintf("Batch %s: %d job(s) failed", batch.ID, len(p.Jobs))
	}
	p.explainFailures()
	_ = e.deliverAndLog(ctx, name, p)
}

func (p *Payload) explainFailures() {
	for _, j := range p.Jobs {
		if j.WriteRestricted {
			p.Message += " (" + model.WriteRestrictedReason + ")"
			return
		}
	}
}

func (payload *Payload) countJobs() {
	payload.SucceededCount, payload.FailedCount = 0, 0
	for _, j := range payload.Jobs {
		switch j.Status {
		case model.JobStatusSucceeded:
			payload.SucceededCount++
		case model.JobStatusFailed, model.JobStatusBlocked:
			payload.FailedCount++
		}
	}
}

// SendTest probes a preset without sending to a job's target.
func (e *Engine) SendTest(ctx context.Context, notifierName string) error {
	return e.deliverAndLog(ctx, notifierName, Payload{
		EventType: "test",
		BatchID:   "test",
		Message:   fmt.Sprintf("Tarmac test notification for %s", notifierName),
		Jobs:      []JobSummary{},
		Timestamp: model.NowUnix(),
	})
}

func (e *Engine) deliverAndLog(ctx context.Context, name string, payload Payload) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	entry := &model.NotificationLog{
		BatchID:      payload.BatchID,
		NotifierName: name,
		EventType:    payload.EventType,
		Payload:      string(body),
	}
	if len(payload.Jobs) == 1 {
		entry.JobID = payload.Jobs[0].ID
	}
	entry.Status, err = e.firstDelivery(ctx, name, payload, body)
	if err != nil {
		entry.Error = err.Error()
	}
	// A delivery timeout must not also suppress its failure record.
	logCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	background := entry.Status == "queued"
	if background {
		entry.Status = "pending"
	}
	if saveErr := e.store.InsertNotificationLog(logCtx, entry); saveErr != nil {
		return errors.Join(err, saveErr)
	}
	if background && entry.ID != 0 {
		// A full channel or shutdown leaves a durable pending receipt for retry.
		select {
		case e.outbox <- delivery{name, queued{entry.ID, payload}}:
		default:
		}
	}
	return err
}

func (e *Engine) deliver(ctx context.Context, name string, payload Payload, body []byte) error {
	notifier, err := e.store.GetNotifier(ctx, name)
	if err != nil {
		return err
	}
	// Presets may change after submission. Manual tests can probe a command
	// before the preset is enabled or a target has been selected.
	if payload.EventType != "test" {
		if err := notifier.ValidateTarget(payload.Target); err != nil {
			return err
		}
	}
	switch notifier.Kind {
	case model.NotifierKindWebhook:
		return e.deliverWebhook(ctx, notifier.Config, body)
	case model.NotifierKindCommand:
		return e.deliverCommand(ctx, notifier.Config, payload, body)
	default:
		return fmt.Errorf("unsupported notifier kind %q", notifier.Kind)
	}
}

func (e *Engine) deliverWebhook(ctx context.Context, cfg model.NotifierConfig, payloadBytes []byte) error {
	if cfg.URL == "" {
		return fmt.Errorf("webhook url is empty")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.URL, bytes.NewReader(payloadBytes))
	if err != nil {
		return errors.New("invalid webhook URL")
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range cfg.Headers {
		req.Header.Set(k, v)
	}
	resp, err := e.httpClient.Do(req)
	if err != nil {
		// net/http wraps the failure with the request URL, which can
		// contain a token in the path or query string.
		var requestErr *url.Error
		if errors.As(err, &requestErr) {
			err = requestErr.Err
		}
		return transientError{fmt.Errorf("webhook request failed: %w", err)}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		err := fmt.Errorf("webhook returned HTTP %d", resp.StatusCode)
		if resp.StatusCode >= 500 || resp.StatusCode == 408 || resp.StatusCode == 429 {
			return transientError{err}
		}
		return err
	}
	return nil
}

func (e *Engine) deliverCommand(ctx context.Context, cfg model.NotifierConfig, payload Payload, payloadBytes []byte) error {
	if cfg.CommandTemplate == "" {
		return fmt.Errorf("command_template is empty")
	}
	tmpl, err := template.New("notify").Parse(cfg.CommandTemplate)
	if err != nil {
		return fmt.Errorf("parse command_template: %w", err)
	}
	var rendered bytes.Buffer
	if err := tmpl.Execute(&rendered, payload); err != nil {
		return fmt.Errorf("execute command_template: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", "-lc", rendered.String())
	// Pass notification data via the environment and stdin so templates
	// can keep user-controlled strings out of shell source.
	cmd.Env = append(os.Environ(),
		"TARMAC_NOTIFY_TARGET="+payload.Target,
		"TARMAC_NOTIFY_EVENT="+payload.EventType,
		"TARMAC_NOTIFY_MESSAGE="+payload.Message,
		"TARMAC_NOTIFY_BATCH_ID="+payload.BatchID,
	)
	cmd.WaitDelay = time.Second
	cmd.Stdin = bytes.NewReader(payloadBytes)
	// A receiver may echo credentials or arbitrarily large diagnostics.
	if err := cmd.Run(); err != nil {
		return transientError{fmt.Errorf("command failed: %w", err)}
	}
	return nil
}
