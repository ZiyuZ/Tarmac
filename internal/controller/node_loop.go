package controller

import (
	"context"
	"time"
)

// Only the controller loop owns pending. A node never polls during its
// handoff: an older heartbeat could otherwise orphan a just-admitted job.
type nodeLoop struct {
	pending     map[string]nodeOperation
	polls       chan struct{}
	dispatching int
}
type nodeOperation struct {
	poll bool
	done chan struct{}
}

func newNodeLoop(limit int) *nodeLoop {
	return &nodeLoop{pending: make(map[string]nodeOperation), polls: make(chan struct{}, limit)}
}

func (l *nodeLoop) busy(id string) bool { _, ok := l.pending[id]; return ok }

// Polls and handoffs have independent budgets. Reserve a dispatch slot
// before claiming a job so it never sits in syncing behind another transfer.
func (l *nodeLoop) full() bool { return l.dispatching >= cap(l.polls) }

func (l *nodeLoop) start(ctx context.Context, id string, poll bool, run func()) {
	op := nodeOperation{poll: poll, done: make(chan struct{})}
	l.pending[id] = op
	if !poll {
		l.dispatching++
	}
	go func() {
		defer close(op.done)
		if poll {
			select {
			case l.polls <- struct{}{}:
				defer func() { <-l.polls }()
			case <-ctx.Done():
				return
			}
		}
		run()
	}()
}

func (l *nodeLoop) wait() {
	for _, op := range l.pending {
		<-op.done
	}
}

// A slow poll can finish on a later tick. Consume that result once before
// polling again, even for nodes whose normal latency exceeds the budget.
func (c *Controller) cycle(ctx context.Context, l *nodeLoop, budget time.Duration) {
	nodes, err := c.store.ListNodes(ctx)
	if err != nil {
		return
	}
	fresh := make(map[string]bool)
	for id, op := range l.pending {
		select {
		case <-op.done:
			delete(l.pending, id)
			fresh[id] = op.poll
			if !op.poll {
				l.dispatching--
			}
		default:
		}
	}
	for _, n := range nodes {
		if n.Enabled && !l.busy(n.ID) && !fresh[n.ID] {
			l.start(ctx, n.ID, true, func() { c.reconcileNode(ctx, n) })
		}
	}
	var deadline <-chan time.Time
	if budget > 0 {
		deadline = time.After(budget)
	}
	for id, op := range l.pending {
		if !op.poll {
			continue
		}
		select {
		case <-op.done:
			delete(l.pending, id)
		case <-deadline:
			goto dispatch
		case <-ctx.Done():
			return
		}
	}
dispatch:
	// Also collect fast polls that finished behind the slow one in map order.
	for id, op := range l.pending {
		if op.poll {
			select {
			case <-op.done:
				delete(l.pending, id)
			default:
			}
		}
	}
	if ctx.Err() == nil {
		if budget == 0 {
			c.scheduleQueuedJobs(ctx)
		} else {
			c.schedule(ctx, l)
		}
	}
}
