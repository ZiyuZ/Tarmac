package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
)

func cmdSettings(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("settings", flag.ContinueOnError)
	fs.SetOutput(stderr)
	address := fs.String("address", "", "Controller URL")
	fs.StringVar(address, "a", "", "Shorthand for --address")

	retries := fs.Int("default-max-retries", 0, "Default automatic retries for newly submitted jobs (0–10)")
	onFailure := fs.String("default-on-failure", "", "Default batch failure policy (continue|stop_batch)")
	notifyOn := fs.String("default-notify-on", "", "Default notification policy (smart|batch_only|every_job|failure_only|none)")
	notifyDebounce := fs.Int("default-notify-debounce", 0, "Default failure alert debounce window in seconds (0–600)")
	notifyWebCancel := fs.Bool("notify-on-web-cancel", false, "Notify on manual web cancellations (true|false)")
	notifyTTL := fs.Int("notify-ttl-minutes", 0, "Notification retry expiry in minutes (1–1440)")
	reportDigits := fs.Int("report-digits", 0, "Reported significant digits for future dispatches (0=original, or 3–12)")
	artifactMaxMB := fs.Int("artifact-max-mb", 0, "Auto-collected artifacts size limit in MB (1–2048)")
	autoArchive := fs.Int("auto-archive-hours", 0, "Auto-archive completed batches after hours (0=off, 24, 72, 168)")
	autoPurge := fs.Int("auto-purge-days", 0, "Auto-delete archived batches after days (0=off, 7, 30, 90)")
	cancelGrace := fs.Int("cancel-grace-seconds", 0, "Grace period in seconds before SIGKILL on cancel (1–120)")
	externalGPU := fs.Int("external-gpu-busy-percent", 0, "External GPU VRAM busy threshold percent (0=off, 1–100)")
	restrictWrites := fs.Bool("restrict-writes", false, "Restrict Linux job writes to output, temp, and resource directories (true|false)")
	sampleInterval := fs.Int("sample-interval", 0, "Resource sampling interval in seconds (5, 10, 30, 60)")
	usageRetention := fs.Int("usage-retention-hours", 0, "Node usage history retention in hours (1–168)")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("usage: tarmac settings [flags]")
	}

	patch := map[string]any{}
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "default-max-retries":
			patch["default_max_retries"] = *retries
		case "default-on-failure":
			patch["default_on_failure"] = *onFailure
		case "default-notify-on":
			patch["default_notify_on"] = *notifyOn
		case "default-notify-debounce":
			patch["default_notify_debounce_sec"] = *notifyDebounce
		case "notify-on-web-cancel":
			patch["notify_on_web_cancel"] = *notifyWebCancel
		case "notify-ttl-minutes":
			patch["notify_ttl_minutes"] = *notifyTTL
		case "report-digits":
			patch["report_significant_digits"] = *reportDigits
		case "artifact-max-mb":
			patch["artifact_max_mb"] = *artifactMaxMB
		case "auto-archive-hours":
			patch["auto_archive_hours"] = *autoArchive
		case "auto-purge-days":
			patch["auto_purge_days"] = *autoPurge
		case "cancel-grace-seconds":
			patch["cancel_grace_seconds"] = *cancelGrace
		case "external-gpu-busy-percent":
			patch["external_gpu_busy_percent"] = *externalGPU
		case "restrict-writes":
			patch["restrict_writes"] = *restrictWrites
		case "sample-interval":
			patch["sample_interval_sec"] = *sampleInterval
		case "usage-retention-hours":
			patch["usage_retention_hours"] = *usageRetention
		}
	})

	method := http.MethodGet
	var body any
	if len(patch) > 0 {
		method = http.MethodPut
		body = patch
	}
	_, raw, err := newAPIClient(*address).doJSON(context.Background(), method, "/api/settings", body, nil)
	if err != nil {
		return err
	}
	_, err = stdout.Write(raw)
	return err
}
