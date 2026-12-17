package controller

import (
	"encoding/json"
	"sync"
)

// SSEEvent represents a server-sent event broadcast to Web UI and CLI clients.
type SSEEvent struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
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
	// Reserve 1 extra slot beyond 64 normal events for a coalesced resync signal.
	ch := make(chan SSEEvent, 65)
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

// Publish broadcasts an event to all subscribers. If a slow subscriber's buffer
// fills up, a coalesced "resync" event is queued in the reserved tail slot.
func (h *EventHub) Publish(eventType string, data any) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if len(h.subs) == 0 {
		return
	}
	// Snapshot mutable jobs and nodes before their publishers resume work.
	payload, err := json.Marshal(data)
	if err != nil {
		return
	}
	ev := SSEEvent{Type: eventType, Data: payload}
	resync := SSEEvent{Type: "resync", Data: json.RawMessage(`{}`)}
	for ch := range h.subs {
		if len(ch) < 64 {
			select {
			case ch <- ev:
				continue
			default:
			}
		}
		select {
		case ch <- resync:
		default:
		}
	}
}

func formatSSE(ev SSEEvent) []byte {
	return []byte("event: " + ev.Type + "\ndata: " + string(ev.Data) + "\n\n")
}
