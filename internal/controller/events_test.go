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

func TestNotifierChangesInvalidateListWithoutBroadcastingConfig(t *testing.T) {
	env := setupTestController(t)
	events, stop := env.ctrl.events.Subscribe()
	defer stop()
	url := env.baseURL + "/api/notifiers"
	channel := map[string]any{
		"name": "orca", "kind": "command", "enabled": true,
		"config": map[string]string{"command_template": "private command"},
	}
	check := func(method, path string, body any, want int) {
		t.Helper()
		if code, data := doJSONReq(t, method, url+path, body); code != want {
			t.Fatalf("%s %s: %d %s", method, path, code, data)
		}
		select {
		case ev := <-events:
			if want != 200 || ev.Type != "notifiers_changed" || string(ev.Data) != "null" {
				t.Fatalf("unexpected event: %s %s", ev.Type, ev.Data)
			}
		default:
			if want == 200 {
				t.Fatal("missing channel change event")
			}
		}
	}
	check("POST", "", channel, 200)
	channel["enabled"] = false
	check("POST", "", channel, 200)
	check("DELETE", "/orca", nil, 200)
	check("DELETE", "/orca", nil, 404)
}
