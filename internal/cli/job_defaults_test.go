package cli

import (
	"net/http"
	"testing"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func TestRunDefaultsAndOverrides(t *testing.T) {
	addr := startCLIEnv(t)
	client := newAPIClient(addr)
	if _, _, err := client.doJSON(t.Context(), http.MethodPut, "/api/settings", map[string]any{
		"default_max_retries": 3, "default_on_failure": "stop_batch", "default_notify_on": "none",
	}, nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		batch   string
		flags   []string
		retries int
		failure model.BatchFailurePolicy
		notify  model.NotifyPolicy
	}{
		{"defaults", nil, 3, model.OnFailureStopBatch, model.NotifyNone},
		{"override", []string{"--retries", "0", "--on-failure", "continue", "--notify-on", "smart"}, 0, model.OnFailureContinue, model.NotifySmart},
		{"short", []string{"-r", "0"}, 0, model.OnFailureStopBatch, model.NotifyNone},
	} {
		t.Run(tc.batch, func(t *testing.T) {
			args := []string{"run", "--address", addr, "--batch", tc.batch, "--node", "not-registered", "--work-dir", t.TempDir()}
			args = append(args, tc.flags...)
			runCLI(t, append(args, "--", "true")...)
			var result struct {
				Batch model.Batch
				Jobs  []model.Job
			}
			if _, _, err := client.doJSON(t.Context(), http.MethodGet, "/api/batches/"+tc.batch, nil, &result); err != nil {
				t.Fatal(err)
			}
			if len(result.Jobs) != 1 || result.Jobs[0].MaxRetries != tc.retries || result.Batch.OnFailure != tc.failure || result.Batch.NotifyOn != tc.notify {
				t.Fatalf("policies mismatch: %+v", result)
			}
		})
	}
}
