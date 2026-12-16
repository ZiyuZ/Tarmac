package cli

import (
	"encoding/json"
	"net/http"
	"strconv"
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

func TestCLISettingsAndJobRetryOverride(t *testing.T) {
	addr := startCLIEnv(t)
	var settings struct {
		Default int `json:"default_max_retries"`
	}
	for _, n := range []int{2, 0} {
		runCLI(t, "-a", addr, "settings", "--default-max-retries", strconv.Itoa(n))
		if err := json.Unmarshal([]byte(runCLI(t, "-a", addr, "settings")), &settings); err != nil || settings.Default != n {
			t.Fatal(settings, err)
		}
		var job model.Job
		raw := runCLI(t, "-a", addr, "run", "--node", "not-registered", "--work-dir", t.TempDir(), "--", "true")
		if err := json.Unmarshal([]byte(raw), &job); err != nil || readSubmittedJob(t, addr, job.ID).MaxRetries != n {
			t.Fatal(raw, err)
		}
		runCLI(t, "-a", addr, "edit", "--retries", strconv.Itoa(2-n), job.ID)
		var got model.Job
		if _, _, err := newAPIClient(addr).doJSON(t.Context(), "GET", "/api/jobs/"+job.ID, nil, &got); err != nil || got.MaxRetries != 2-n || got.ConfigRevision != 2 {
			t.Fatal(got, err)
		}
	}
}
