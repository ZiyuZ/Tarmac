package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"text/template"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

// Payload is the structured notification payload delivered to webhooks and templates.
type Payload struct {
	EventType      string       `json:"event_type"` // "failure_batch" | "batch_summary" | "job_done"
	BatchID        string       `json:"batch_id"`
	Target         string       `json:"target,omitempty"`
	Message        string       `json:"message"`
	Jobs           []*model.Job `json:"jobs"`
	FailedCount    int          `json:"failed_count"`
	SucceededCount int          `json:"succeeded_count"`
	Timestamp      int64        `json:"timestamp"`
}

type batchPending struct {
	timer      *time.Timer
	failedJobs map[string]*model.Job
}

// Engine evaluates notification policies, coalesces smart alerts, and delivers notifications.
type Engine struct {
	store      *store.Store
	httpClient *http.Client

	mu      sync.Mutex
	pending map[string]*batchPending
}

// NewEngine creates a new notification Engine.
func NewEngine(st *store.Store, httpClient *http.Client) *Engine {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	return &Engine{
		store:      st,
		httpClient: httpClient,
		pending:    make(map[string]*batchPending),
	}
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
	if job == nil {
		return
	}
	batch, err := e.store.GetBatch(ctx, job.BatchID)
	if err != nil {
		return
	}
	if batch.NotifyOn == model.NotifyNone || batch.NotifierRef == "" {
		return
	}

	jobs, err := e.store.ListJobs(ctx, store.JobFilter{BatchID: batch.ID})
	if err != nil {
		return
	}
	allTerminal := len(jobs) > 0
	for _, j := range jobs {
		if !j.Status.IsTerminal() {
			allTerminal = false
			break
		}
	}

	switch batch.NotifyOn {
	case model.NotifyEveryJob:
		e.send(ctx, batch, "job_done", []*model.Job{job}, fmt.Sprintf("Job %s (%s) finished: %s", job.Name, job.ID, job.Status))
		if allTerminal {
			e.emitBatchSummary(ctx, batch, jobs)
		}

	case model.NotifyFailureOnly:
		if job.Status == model.JobStatusFailed {
			e.send(ctx, batch, "job_done", []*model.Job{job}, fmt.Sprintf("Job %s (%s) failed: %s", job.Name, job.ID, job.FailureReason))
		}

	case model.NotifyBatchOnly:
		if allTerminal {
			e.emitBatchSummary(ctx, batch, jobs)
		}

	case model.NotifySmart, "":
		if allTerminal {
			e.cancelPending(batch.ID)
			e.emitBatchSummary(ctx, batch, jobs)
			return
		}
		if job.Status == model.JobStatusFailed {
			e.scheduleSmartFailure(batch, job)
		}
	}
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
			failedJobs: make(map[string]*model.Job),
		}
		p.timer = time.AfterFunc(debounce, func() {
			e.flushSmartFailure(batch.ID)
		})
		e.pending[batch.ID] = p
	}
	p.failedJobs[job.ID] = job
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

	batch, err := e.store.GetBatch(ctx, batchID)
	if err != nil {
		return
	}
	failed := make([]*model.Job, 0, len(p.failedJobs))
	for _, j := range p.failedJobs {
		failed = append(failed, j)
	}
	msg := fmt.Sprintf("Batch %s: %d job(s) failed", batchID, len(failed))
	e.send(ctx, batch, "failure_batch", failed, msg)
}

func (e *Engine) emitBatchSummary(ctx context.Context, batch *model.Batch, allJobs []*model.Job) {
	cursor := batch.SummaryCursorAt
	var delta []*model.Job
	var maxFinished int64

	for _, j := range allJobs {
		if j.FinishedAt > cursor {
			delta = append(delta, j)
			if j.FinishedAt > maxFinished {
				maxFinished = j.FinishedAt
			}
		}
	}
	if len(delta) == 0 {
		// Fallback if jobs were marked terminal without FinishedAt set.
		if cursor == 0 && len(allJobs) > 0 {
			delta = allJobs
			maxFinished = model.NowUnix()
		} else {
			return
		}
	}

	var failed, succeeded int
	for _, j := range delta {
		switch j.Status {
		case model.JobStatusSucceeded:
			succeeded++
		case model.JobStatusFailed, model.JobStatusBlocked:
			failed++
		}
	}

	msg := fmt.Sprintf("Batch %s summary: %d job(s) finished (%d succeeded, %d failed/blocked)",
		batch.ID, len(delta), succeeded, failed)
	e.send(ctx, batch, "batch_summary", delta, msg)

	if maxFinished > batch.SummaryCursorAt {
		batch.SummaryCursorAt = maxFinished
		_ = e.store.UpdateBatch(ctx, batch)
	}
}

func (e *Engine) send(ctx context.Context, batch *model.Batch, eventType string, jobs []*model.Job, msg string) {
	notifierName, target := parseNotifierRef(batch.NotifierRef)
	if notifierName == "" {
		return
	}
	notifier, err := e.store.GetNotifier(ctx, notifierName)
	if err != nil || !notifier.Enabled {
		return
	}

	var failedCount, succeededCount int
	for _, j := range jobs {
		switch j.Status {
		case model.JobStatusSucceeded:
			succeededCount++
		case model.JobStatusFailed, model.JobStatusBlocked:
			failedCount++
		}
	}

	payload := Payload{
		EventType:      eventType,
		BatchID:        batch.ID,
		Target:         target,
		Message:        msg,
		Jobs:           jobs,
		FailedCount:    failedCount,
		SucceededCount: succeededCount,
		Timestamp:      model.NowUnix(),
	}
	payloadBytes, _ := json.Marshal(payload)

	var jobID string
	if len(jobs) == 1 {
		jobID = jobs[0].ID
	}

	var deliverErr error
	switch notifier.Kind {
	case model.NotifierKindWebhook:
		deliverErr = e.deliverWebhook(ctx, notifier.Config, payloadBytes)
	case model.NotifierKindCommand:
		deliverErr = e.deliverCommand(ctx, notifier.Config, payload, payloadBytes)
	default:
		deliverErr = fmt.Errorf("unsupported notifier kind %q", notifier.Kind)
	}

	logEntry := &model.NotificationLog{
		BatchID:      batch.ID,
		JobID:        jobID,
		NotifierName: notifier.Name,
		EventType:    eventType,
		Status:       "sent",
		Payload:      string(payloadBytes),
	}
	if deliverErr != nil {
		logEntry.Status = "failed"
		logEntry.Error = deliverErr.Error()
	}
	_ = e.store.InsertNotificationLog(ctx, logEntry)
}

// SendTest sends a test notification via the named notifier and logs it to notification_logs.
func (e *Engine) SendTest(ctx context.Context, notifierName string) error {
	notifier, err := e.store.GetNotifier(ctx, notifierName)
	if err != nil {
		return err
	}

	payload := Payload{
		EventType: "test",
		BatchID:   "test",
		Message:   fmt.Sprintf("Tarmac test notification for %s", notifier.Name),
		Jobs:      []*model.Job{},
		Timestamp: model.NowUnix(),
	}
	payloadBytes, _ := json.Marshal(payload)

	var deliverErr error
	switch notifier.Kind {
	case model.NotifierKindWebhook:
		deliverErr = e.deliverWebhook(ctx, notifier.Config, payloadBytes)
	case model.NotifierKindCommand:
		deliverErr = e.deliverCommand(ctx, notifier.Config, payload, payloadBytes)
	default:
		deliverErr = fmt.Errorf("unsupported notifier kind %q", notifier.Kind)
	}

	logEntry := &model.NotificationLog{
		BatchID:      "test",
		NotifierName: notifier.Name,
		EventType:    "test",
		Status:       "sent",
		Payload:      string(payloadBytes),
	}
	if deliverErr != nil {
		logEntry.Status = "failed"
		logEntry.Error = deliverErr.Error()
	}
	_ = e.store.InsertNotificationLog(ctx, logEntry)
	return deliverErr
}

func (e *Engine) deliverWebhook(ctx context.Context, cfg model.NotifierConfig, payloadBytes []byte) error {
	if cfg.URL == "" {
		return fmt.Errorf("webhook url is empty")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.URL, bytes.NewReader(payloadBytes))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range cfg.Headers {
		req.Header.Set(k, v)
	}
	resp, err := e.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("webhook returned HTTP %d", resp.StatusCode)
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
	// Keep user-controlled strings out of the shell source. Existing template
	// fields remain supported. The complete payload is available on stdin.
	cmd.Env = append(os.Environ(),
		"TARMAC_NOTIFY_TARGET="+payload.Target,
		"TARMAC_NOTIFY_EVENT="+payload.EventType,
		"TARMAC_NOTIFY_MESSAGE="+payload.Message,
		"TARMAC_NOTIFY_BATCH_ID="+payload.BatchID,
	)
	cmd.WaitDelay = time.Second
	cmd.Stdin = bytes.NewReader(payloadBytes)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("command failed: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func parseNotifierRef(ref string) (name, target string) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", ""
	}
	if n, t, ok := strings.Cut(ref, ":"); ok {
		return strings.TrimSpace(n), strings.TrimSpace(t)
	}
	return ref, ""
}
