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
	BatchID      string          `json:"batch_id,omitempty"` // Included in a multi-batch digest.
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Status       model.JobStatus `json:"status"`
	Attempt      int             `json:"attempt"`
	ExecutionID  string          `json:"execution_id"`
	AssignedNode string          `json:"assigned_node,omitempty"`
	ExitCode     *int            `json:"exit_code,omitempty"`
}

func summarize(job *model.Job) JobSummary {
	s := JobSummary{
		ID: job.ID, Name: job.Name, Status: job.Status, Attempt: job.Attempt,
		ExecutionID: job.ExecutionID, AssignedNode: job.AssignedNode,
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

	ttlSeconds atomic.Int64
	mu         sync.Mutex
	pending    map[string]*batchPending
	summaries  map[string]chan struct{}
}

// NewEngine creates a new notification Engine.
func NewEngine(st *store.Store, httpClient *http.Client) *Engine {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	e := &Engine{
		store:      st,
		httpClient: httpClient,
		pending:    make(map[string]*batchPending),
		summaries:  make(map[string]chan struct{}),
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

// OnJobTerminal should be called by the Controller whenever a job transitions to a terminal state.
func (e *Engine) OnJobTerminal(ctx context.Context, job *model.Job) {
	if job == nil || !job.Status.IsTerminal() {
		return
	}
	batch, err := e.store.GetBatch(ctx, job.BatchID)
	if err != nil {
		return
	}
	if batch.PurgePending || batch.NotifierRef == "" {
		return
	}
	switch batch.NotifyOn {
	case model.NotifyFailureOnly:
		if job.Status == model.JobStatusFailed {
			msg := fmt.Sprintf("Job %s (%s) failed", job.Name, job.ID)
			if job.ExitCode != nil {
				msg += fmt.Sprintf(" (exit code %d)", *job.ExitCode)
			}
			e.send(ctx, batch, job.FinishedAt, "job_done", []JobSummary{summarize(job)}, msg)
		}
		return
	case model.NotifyEveryJob:
		if !job.CancelAcknowledged() {
			e.send(ctx, batch, job.FinishedAt, "job_done", []JobSummary{summarize(job)}, fmt.Sprintf("Job %s (%s) finished: %s", job.Name, job.ID, job.Status))
		}
	case model.NotifySmart, model.NotifyBatchOnly:
	default:
		return
	}
	e.checkBatch(ctx, batch, job)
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

	var latest int64
	failed := make([]JobSummary, 0, len(p.failedJobs))
	for _, j := range p.failedJobs {
		// Manual retries can supersede a failure during the debounce window.
		current, err := e.store.GetJob(ctx, j.ID)
		if err == nil && current.Status == model.JobStatusFailed && current.Attempt == j.Attempt && current.ExecutionID == j.ExecutionID {
			latest = max(latest, current.FinishedAt)
			failed = append(failed, j)
		}
	}
	if len(failed) == 0 {
		return
	}
	batch, err := e.store.GetBatch(ctx, batchID)
	if err != nil || batch.PurgePending || batch.NotifyOn != model.NotifySmart || batch.NotifierRef == "" {
		return
	}
	msg := fmt.Sprintf("Batch %s: %d job(s) failed", batchID, len(failed))
	e.send(ctx, batch, latest, "failure_batch", failed, msg)
}

// Serialize delivery for this batch only. Concurrent terminal events recheck
// the stored receipts once the in-flight notification has finished.
func (e *Engine) checkBatch(ctx context.Context, batch *model.Batch, job *model.Job) {
	for {
		e.mu.Lock()
		done := e.summaries[batch.ID]
		if done == nil {
			e.summaries[batch.ID] = make(chan struct{})
			e.mu.Unlock()
			break
		}
		e.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-done:
		}
	}
	defer func() {
		e.mu.Lock()
		close(e.summaries[batch.ID])
		delete(e.summaries, batch.ID)
		e.mu.Unlock()
	}()

	jobs, err := e.store.ListJobs(ctx, store.JobFilter{BatchID: batch.ID})
	if err != nil {
		return
	}
	for _, j := range jobs {
		if !j.Status.IsTerminal() {
			if batch.NotifyOn == model.NotifySmart && job.Status == model.JobStatusFailed {
				e.scheduleSmartFailure(batch, job)
			}
			return
		}
	}
	e.cancelPending(batch.ID)
	sent, err := e.store.SummarizedJobs(ctx, batch.ID)
	if err != nil {
		return
	}
	var delta []JobSummary
	var latest int64
	for _, j := range jobs {
		if !sent[j.ID] && !j.CancelAcknowledged() {
			latest = max(latest, j.FinishedAt)
			delta = append(delta, summarize(j))
		}
	}
	if len(delta) > 0 {
		// A job callback or another summary may have been in flight while the
		// recipient changed. Resolve the new delivery independently.
		current, err := e.store.GetBatch(ctx, batch.ID)
		if err != nil || current.PurgePending || current.NotifierRef == "" {
			return
		}
		switch current.NotifyOn {
		case model.NotifySmart, model.NotifyBatchOnly, model.NotifyEveryJob:
			e.send(ctx, current, latest, "batch_summary", delta, "")
		}
	}
}

func (e *Engine) send(ctx context.Context, batch *model.Batch, finishedAt int64, eventType string, jobs []JobSummary, msg string) {
	notifierName, target := model.ParseNotifierRef(batch.NotifierRef)
	payload := Payload{
		EventType: eventType,
		BatchID:   batch.ID,
		Target:    target,
		Message:   msg,
		Jobs:      jobs,
		Timestamp: model.NowUnix(),
	}
	if finishedAt > 0 && finishedAt < payload.Timestamp {
		payload.Timestamp = finishedAt
	}
	payload.countJobs()
	if eventType == "batch_summary" {
		payload.Message = fmt.Sprintf("Batch %s summary: %d job(s) finished (%d succeeded, %d failed/blocked)", batch.ID, len(jobs), payload.SucceededCount, payload.FailedCount)
	}
	_ = e.deliverAndLog(ctx, notifierName, payload)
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
	return errors.Join(err, e.store.InsertNotificationLog(logCtx, entry))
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
