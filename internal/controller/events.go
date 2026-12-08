package controller

import (
	"encoding/json"
	"sync"
)

// SSEEvent represents a server-sent event broadcast to Web UI and CLI clients.
type SSEEvent struct {
	Type string `json:"type"`
	Data any    `json:"data"`
}

// EventHub manages SSE subscribers and broadcasts events without blocking callers.
type EventHub struct {
	mu   sync.RWMutex
	subs map[chan SSEEvent]struct{}
}

// NewEventHub creates a new EventHub.
func NewEventHub() *EventHub {
	return &EventHub{
		subs: make(map[chan SSEEvent]struct{}),
	}
}

// Subscribe registers a new subscriber channel and returns an unsubscribe function.
func (h *EventHub) Subscribe() (<-chan SSEEvent, func()) {
	ch := make(chan SSEEvent, 64)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()

	return ch, func() {
		h.mu.Lock()
		if _, ok := h.subs[ch]; ok {
			delete(h.subs, ch)
			close(ch)
		}
		h.mu.Unlock()
	}
}

// Publish broadcasts an event to all subscribers, dropping if a subscriber's buffer is full.
func (h *EventHub) Publish(eventType string, data any) {
	ev := SSEEvent{Type: eventType, Data: data}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for ch := range h.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

func formatSSE(ev SSEEvent) ([]byte, error) {
	b, err := json.Marshal(ev.Data)
	if err != nil {
		return nil, err
	}
	return []byte("event: " + ev.Type + "\ndata: " + string(b) + "\n\n"), nil
}
