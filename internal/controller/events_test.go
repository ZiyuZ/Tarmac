package controller

import "testing"

func TestEventSnapshot(t *testing.T) {
	hub := NewEventHub()
	ch, unsubscribe := hub.Subscribe()
	defer unsubscribe()
	data := map[string]string{"status": "queued"}
	hub.Publish("job_updated", data)
	data["status"] = "running"
	select {
	case ev := <-ch:
		if got := string(formatSSE(ev)); got != "event: job_updated\ndata: {\"status\":\"queued\"}\n\n" {
			t.Fatalf("snapshot changed: %q", got)
		}
	default:
		t.Fatal("missing event")
	}
}
