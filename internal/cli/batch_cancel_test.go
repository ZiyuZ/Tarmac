package cli

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCancelBatchAndDirectPurgeCLI(t *testing.T) {
	serverURL := startCLIEnv(t)
	runCLI(t, "node", "pause", "-a", serverURL, "local")

	// Submit two queued jobs in batch b1 and cancel + archive via CLI.
	runCLI(t, "run", "-a", serverURL, "--batch", "b1", "--name", "j1", "--work-dir", "", "--", "echo", "1")
	runCLI(t, "run", "-a", serverURL, "--batch", "b1", "--name", "j2", "--work-dir", "", "--", "echo", "2")
	out := runCLI(t, "cancel", "-a", serverURL, "--batch", "--archive", "-t", "b1")
	if !strings.Contains(out, "cancelled 2") || !strings.Contains(out, "(archived)") {
		t.Fatalf("unexpected cancel --batch --archive output: %q", out)
	}

	// Submit a job in b2, cancel without archiving, and purge directly without archiving.
	runCLI(t, "run", "-a", serverURL, "--batch", "b2", "--name", "j1", "--work-dir", "", "--", "echo", "3")
	raw := runCLI(t, "cancel", "-a", serverURL, "--batch", "b2")
	var cancelResp struct {
		BatchID   string `json:"batch_id"`
		Cancelled int    `json:"cancelled"`
		Archived  bool   `json:"archived"`
	}
	if err := json.Unmarshal([]byte(raw), &cancelResp); err != nil {
		t.Fatal(err)
	}
	if cancelResp.BatchID != "b2" || cancelResp.Cancelled != 1 || cancelResp.Archived {
		t.Fatalf("unexpected cancel json: %+v", cancelResp)
	}

	purgeOut := runCLI(t, "purge", "-a", serverURL, "--yes", "b2")
	if !strings.Contains(purgeOut, `"status":"deleted"`) {
		t.Fatalf("expected direct purge of unarchived finished batch: %s", purgeOut)
	}
}
