package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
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

const DefaultTTLMinutes = 30

var retryBackoffs = [...]time.Duration{
	5 * time.Second,
	15 * time.Second,
	45 * time.Second,
	2 * time.Minute,
	5 * time.Minute,
}

const maxRetryAttempts = len(retryBackoffs)

type backgroundKey struct{}

// BackgroundDelivery lets the scheduler persist a receipt and leave network
// I/O to the retry consumer. Explicit tests still deliver synchronously.
func BackgroundDelivery(ctx context.Context) context.Context {
	return context.WithValue(ctx, backgroundKey{}, true)
}

type transientError struct{ error }

func (err transientError) Unwrap() error { return err.error }

func isTransient(err error) bool {
	var temporary transientError
	return errors.As(err, &temporary) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)
}

// JobSummary is shared by callbacks and stored delivery receipts.
type JobSummary struct {
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	Status          model.JobStatus   `json:"status"`
	Attempt         int               `json:"attempt"`
	ExecutionID     string            `json:"execution_id"`
	AssignedNode    string            `json:"assigned_node,omitempty"`
	ExitCode        *int              `json:"exit_code,omitempty"`
	FailureKind     model.FailureKind `json:"failure_kind,omitempty"`
	FailureReason   string            `json:"failure_reason,omitempty"`
	BatchPaused     bool              `json:"batch_paused,omitempty"`
	WriteRestricted bool              `json:"write_restricted,omitempty"`
}

func summarize(job *model.Job) JobSummary {
	s := JobSummary{
		ID: job.ID, Name: job.Name, Status: job.Status, Attempt: job.Attempt,
		ExecutionID: job.ExecutionID, AssignedNode: job.AssignedNode,
		FailureKind:     job.FailureKind,
		WriteRestricted: job.Status == model.JobStatusFailed && job.FailureKind == model.FailureWriteRestriction,
	}
	if job.FailureKind == model.FailureVRAMGuard {
		s.FailureReason = job.FailureReason
		s.BatchPaused = job.BatchPaused
	}
	if job.ExitCode != nil {
		v := *job.ExitCode
		s.ExitCode = &v
	}
	return s
}

// Payload is the structured notification payload delivered to webhooks and templates.
type Payload struct {
	EventType      string       `json:"event_type"` // "failure_batch" | "batch_summary" | "job_done" | "test"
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

	wake       chan struct{}
	ttlSeconds atomic.Int64
	mu         sync.Mutex
	pending    map[string]*batchPending
	deliveries map[string]chan struct{}
}

func NewEngine(st *store.Store, httpClient *http.Client) *Engine {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	e := &Engine{
		store:      st,
		httpClient: httpClient,
		wake:       make(chan struct{}, 1),
		pending:    make(map[string]*batchPending),
		deliveries: make(map[string]chan struct{}),
	}
	e.SetTTLMinutes(DefaultTTLMinutes)
	return e
}

func (e *Engine) SetTTLMinutes(minutes int) {
	e.ttlSeconds.Store(int64(minutes) * 60)
}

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
		j.BatchPaused = batch.Paused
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
		last := batch.NotifyOn == model.NotifyEveryJob && complete && len(jobs) == 1
		e.sendJob(ctx, batch, current, last)
	case model.NotifySmart, model.NotifyBatchOnly:
		if !complete {
			if current != nil && current.Status == model.JobStatusFailed && current.FailureKind == model.FailureVRAMGuard {
				e.sendBatch(ctx, batch, "failure_batch", []*model.Job{current})
			} else if batch.NotifyOn == model.NotifySmart && current != nil && current.Status == model.JobStatusFailed {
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
		p = &batchPending{failedJobs: make(map[string]JobSummary)}
		p.timer = time.AfterFunc(debounce, func() { e.flushSmartFailure(batch.ID) })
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
	var restricted bool
	for _, j := range p.Jobs {
		restricted = restricted || j.WriteRestricted
		if j.FailureKind == model.FailureVRAMGuard {
			p.Message += fmt.Sprintf(". %s: %s. No automatic retry.", j.ID, j.FailureReason)
			if j.BatchPaused {
				p.Message += " Batch paused."
			}
		}
	}
	if restricted {
		p.Message += " (" + model.WriteRestrictedReason + ")"
	}
}

func (p *Payload) countJobs() {
	p.SucceededCount, p.FailedCount = 0, 0
	for _, j := range p.Jobs {
		switch j.Status {
		case model.JobStatusSucceeded:
			p.SucceededCount++
		case model.JobStatusFailed, model.JobStatusBlocked:
			p.FailedCount++
		}
	}
}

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
		Target:       payload.Target,
		EventType:    payload.EventType,
		Payload:      string(body),
	}
	if len(payload.Jobs) == 1 {
		entry.JobID = payload.Jobs[0].ID
	}

	var receipts []store.NotificationReceipt
	if payload.EventType != "test" {
		receipts = make([]store.NotificationReceipt, 0, len(payload.Jobs))
		for _, j := range payload.Jobs {
			receipts = append(receipts, store.NotificationReceipt{
				JobID: j.ID, Attempt: j.Attempt, ExecutionID: j.ExecutionID, Status: j.Status,
			})
		}
	}

	now := model.NowUnix()
	switch {
	case payload.EventType == "test":
		if err = e.deliver(ctx, name, payload, body); err != nil {
			entry.Status, entry.Error = "failed", err.Error()
		} else {
			entry.Status = "sent"
		}
	case now-payload.Timestamp >= e.ttlSeconds.Load():
		entry.Status = "expired"
	case ctx.Value(backgroundKey{}) == true:
		entry.Status = "pending"
		entry.NextRetryAt = now
	default:
		if err = e.deliver(ctx, name, payload, body); err == nil {
			entry.Status = "sent"
		} else if isTransient(err) {
			entry.Status = "pending"
			entry.Attempts = 1
			entry.NextRetryAt = now + int64(retryBackoffs[0]/time.Second)
			entry.Error = err.Error()
		} else {
			entry.Status, entry.Error = "failed", err.Error()
		}
	}

	logCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if saveErr := e.store.InsertNotificationLog(logCtx, entry, receipts...); saveErr != nil {
		return errors.Join(err, saveErr)
	}
	if entry.Status == "pending" {
		select {
		case e.wake <- struct{}{}:
		default:
		}
	}
	return err
}

// StartRetries runs the single background delivery/retry consumer.
func (e *Engine) StartRetries(parent context.Context) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for ctx.Err() == nil {
			select {
			case <-ctx.Done():
				return
			case <-e.wake:
				e.processDue(ctx)
			case <-ticker.C:
				e.processDue(ctx)
			}
		}
	}()
	return func() { cancel(); <-done }
}

func (e *Engine) processDue(ctx context.Context) {
	now := model.NowUnix()
	rows, err := e.store.ListDueNotifications(ctx, now)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("list due notifications: %v", err)
		}
		return
	}
	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}
		e.deliverPendingRow(ctx, row)
	}
}

func (e *Engine) deliverPendingRow(ctx context.Context, row *model.NotificationLog) {
	var p Payload
	if json.Unmarshal([]byte(row.Payload), &p) != nil || p.EventType == "test" {
		_ = e.store.UpdateNotificationDelivery(ctx, row.ID, "failed", row.Attempts, 0, "invalid pending notification")
		return
	}
	now := model.NowUnix()
	if now-p.Timestamp >= e.ttlSeconds.Load() {
		_ = e.store.UpdateNotificationDelivery(ctx, row.ID, "expired", row.Attempts, 0, "")
		return
	}
	err := e.deliver(ctx, row.NotifierName, p, []byte(row.Payload))
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if err == nil {
		_ = e.store.UpdateNotificationDelivery(recordCtx, row.ID, "sent", row.Attempts+1, 0, "")
		return
	}
	attempts := row.Attempts + 1
	if isTransient(err) && attempts < maxRetryAttempts {
		delay := retryBackoffs[min(attempts-1, len(retryBackoffs)-1)]
		_ = e.store.UpdateNotificationDelivery(recordCtx, row.ID, "pending", attempts, now+int64(delay/time.Second), err.Error())
		return
	}
	_ = e.store.UpdateNotificationDelivery(recordCtx, row.ID, "failed", attempts, 0, err.Error())
}

func (e *Engine) deliver(ctx context.Context, name string, payload Payload, body []byte) error {
	notifier, err := e.store.GetNotifier(ctx, name)
	if err != nil {
		return err
	}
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
	cmd.Env = append(os.Environ(),
		"TARMAC_NOTIFY_TARGET="+payload.Target,
		"TARMAC_NOTIFY_EVENT="+payload.EventType,
		"TARMAC_NOTIFY_MESSAGE="+payload.Message,
		"TARMAC_NOTIFY_BATCH_ID="+payload.BatchID,
	)
	cmd.WaitDelay = time.Second
	cmd.Stdin = bytes.NewReader(payloadBytes)
	if err := cmd.Run(); err != nil {
		return transientError{fmt.Errorf("command failed: %w", err)}
	}
	return nil
}
