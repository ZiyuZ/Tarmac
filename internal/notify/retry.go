package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/store"
)

const DefaultTTLMinutes = 30
const retryInterval = 30 * time.Second

func (e *Engine) SetTTLMinutes(minutes int) {
	e.ttlSeconds.Store(int64(minutes) * 60)
}

type recoveryKey struct{}
type backgroundKey struct{}

// BackgroundDelivery lets the scheduler persist a receipt and leave network
// I/O to the existing retry consumer. Explicit probes still report synchronously.
func BackgroundDelivery(ctx context.Context) context.Context {
	return context.WithValue(ctx, backgroundKey{}, true)
}

type delivery struct {
	name string
	item queued
}

// FromReconnectedWorker identifies notifications produced while processing
// a worker's backlog, including dependent jobs blocked by those completions.
func FromReconnectedWorker(ctx context.Context) context.Context {
	return context.WithValue(ctx, recoveryKey{}, true)
}

type transientError struct{ error }

func (err transientError) Unwrap() error { return err.error }

func deliveryStatus(err error) string {
	if err == nil {
		return "sent"
	}
	var temporary transientError
	if errors.As(err, &temporary) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return "pending"
	}
	return "failed"
}

func (e *Engine) firstDelivery(ctx context.Context, name string, p Payload, body []byte) (string, error) {
	if p.EventType == "test" {
		if err := e.deliver(ctx, name, p, body); err != nil {
			return "failed", err
		}
		return "sent", nil
	}
	age := model.NowUnix() - p.Timestamp
	if age >= e.ttlSeconds.Load() {
		return "expired", nil
	}
	if p.Target != "" {
		// Results recovered after a worker outage join the same queue as a
		// disconnected recipient, even if the transport is already healthy.
		if ctx.Value(recoveryKey{}) == true {
			return "pending", nil
		}
		waiting, err := e.store.HasPendingTarget(ctx, name, p.Target)
		if err != nil || waiting {
			return "pending", err
		}
	}
	if ctx.Value(backgroundKey{}) == true {
		return "queued", nil
	}
	err := e.deliver(ctx, name, p, body)
	return deliveryStatus(err), err
}

// StartRetries runs one consumer for the controller. Shutdown waits for the
// active delivery to record its result before the database closes.
func (e *Engine) StartRetries(parent context.Context) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(retryInterval)
		defer ticker.Stop()
		for ctx.Err() == nil {
			select {
			case <-ctx.Done():
				return
			case next := <-e.outbox:
				if err := e.retryGroup(ctx, next.name, []queued{next.item}); err != nil && ctx.Err() == nil {
					log.Printf("notification delivery: %v", err)
				}
			case <-ticker.C:
				if err := e.retryPending(ctx); err != nil && ctx.Err() == nil {
					log.Printf("notification retry: %v", err)
				}
			}
		}
	}()
	return func() { cancel(); <-done }
}

type destination struct {
	name, target string
	// Untargeted webhooks and commands retain their original event contract.
	individual int64
}

type queued struct {
	id      int64
	payload Payload
}

func (e *Engine) retryPending(ctx context.Context) error {
	rows, err := e.store.ListNotificationLogs(ctx, store.NotificationFilter{PendingOnly: true})
	if err != nil {
		return err
	}
	groups := make(map[destination][]queued)
	slices.Reverse(rows)
	for _, row := range rows {
		var p Payload
		if json.Unmarshal([]byte(row.Payload), &p) != nil || p.EventType == "test" {
			if err := e.store.FinishNotifications(ctx, []int64{row.ID}, "failed", "invalid pending notification"); err != nil {
				return err
			}
			continue
		}
		dest := destination{name: row.NotifierName, target: p.Target}
		if p.Target == "" {
			dest.individual = row.ID
		}
		groups[dest] = append(groups[dest], queued{row.ID, p})
	}
	var errs []error
	for dest, items := range groups {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := e.retryGroup(ctx, dest.name, items); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (e *Engine) retryGroup(ctx context.Context, name string, items []queued) error {
	var ids, expired, skipped []int64
	var payloads []Payload
	for _, item := range items {
		p := item.payload
		if model.NowUnix()-p.Timestamp >= e.ttlSeconds.Load() {
			expired = append(expired, item.id)
			continue
		}
		current, err := e.store.PendingJobs(ctx, item.id)
		if err != nil {
			return err
		}
		if len(current) == 0 {
			skipped = append(skipped, item.id)
			continue
		}
		if len(current) != len(p.Jobs) {
			p.Jobs = slices.DeleteFunc(p.Jobs, func(j JobSummary) bool { return !current[j.ID] })
			p.countJobs()
			p.Message = fmt.Sprintf("Batch %s: %d job(s) finished (%d succeeded, %d failed/blocked)", p.BatchID, len(p.Jobs), p.SucceededCount, p.FailedCount)
			p.explainFailures()
		}
		ids = append(ids, item.id)
		payloads = append(payloads, p)
	}
	if err := e.store.FinishNotifications(ctx, expired, "expired", ""); err != nil {
		return err
	}
	if err := e.store.FinishNotifications(ctx, skipped, "skipped", ""); err != nil {
		return err
	}
	if len(payloads) == 0 {
		return nil
	}
	p := payloads[0]
	if len(payloads) > 1 {
		p = digest(payloads)
	}
	body, err := json.Marshal(p)
	if err != nil {
		return err
	}
	err = e.deliver(ctx, name, p, body)
	detail := ""
	if err != nil {
		detail = err.Error()
	}
	recordCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	return e.store.FinishNotifications(recordCtx, ids, deliveryStatus(err), detail)
}

// A job event, a smart failure and the final summary can cover the same
// attempt. PendingJobs has already filtered superseded attempts.
func digest(events []Payload) Payload {
	d := Payload{EventType: "digest", Timestamp: model.NowUnix(), Target: events[0].Target}
	seen := map[string]bool{}
	batches := map[string]*Payload{}
	var order []string
	for _, p := range events {
		for _, j := range p.Jobs {
			if seen[j.ID] {
				continue
			}
			seen[j.ID] = true
			j.BatchID = p.BatchID
			d.Jobs = append(d.Jobs, j)
			if batches[p.BatchID] == nil {
				order = append(order, p.BatchID)
				batches[p.BatchID] = &Payload{}
			}
			b := batches[p.BatchID]
			b.BatchComplete = b.BatchComplete || p.BatchComplete
			b.Jobs = append(b.Jobs, j)
		}
	}
	d.countJobs()
	if len(order) == 1 {
		d.BatchID = order[0]
		d.BatchComplete = batches[d.BatchID].BatchComplete
	}
	var msg strings.Builder
	fmt.Fprintf(&msg, "Completed jobs: %d", len(d.Jobs))
	for _, id := range order {
		b := batches[id]
		b.countJobs()
		fmt.Fprintf(&msg, "\n%s: %d succeeded, %d failed/blocked", id, b.SucceededCount, b.FailedCount)
		if cancelled := len(b.Jobs) - b.SucceededCount - b.FailedCount; cancelled > 0 {
			fmt.Fprintf(&msg, ", %d cancelled", cancelled)
		}
		if b.BatchComplete {
			msg.WriteString(" (batch complete)")
		}
	}
	d.Message = msg.String()
	d.explainFailures()
	return d
}
