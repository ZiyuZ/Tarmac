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
	sampleInterval := fs.Int("sample-interval", 0, "Resource sampling interval in seconds (5–300)")
	usageRetention := fs.Int("usage-retention-hours", 0, "Node usage history retention in hours (1–720)")
	diskGuard := fs.Bool("disk-guard", false, "Protect against low disk space (true|false)")
	diskMin := fs.Int("disk-guard-min-free-gb", 0, "Minimum available disk space in GiB")
	diskPause := fs.Bool("disk-guard-pause-batch", false, "Pause batch on disk guard stop (true|false)")
	vramGuard := fs.Bool("vram-guard", false, "Stop jobs on sustained device VRAM pressure (true|false)")
	vramPercent := fs.Int("vram-guard-percent", 0, "VRAM guard threshold percent (50–99)")
	vramSeconds := fs.Int("vram-guard-seconds", 0, "VRAM guard sustained duration in seconds (5–600)")
	vramPauseBatch := fs.Bool("vram-guard-pause-batch", false, "Pause batch on VRAM guard stop (true|false)")

	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("usage: tarmac settings [flags]")
	}

	patch := map[string]any{}
	diskPatch := map[string]any{}
	vramPatch := map[string]any{}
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
			patch["usage_sample_interval_sec"] = *sampleInterval
		case "usage-retention-hours":
			patch["usage_retention_hours"] = *usageRetention
		case "disk-guard":
			diskPatch["enabled"] = *diskGuard
		case "disk-guard-min-free-gb":
			diskPatch["min_free_gb"] = *diskMin
		case "disk-guard-pause-batch":
			diskPatch["pause_batch"] = *diskPause
		case "vram-guard":
			vramPatch["enabled"] = *vramGuard
		case "vram-guard-percent":
			vramPatch["percent"] = *vramPercent
		case "vram-guard-seconds":
			vramPatch["seconds"] = *vramSeconds
		case "vram-guard-pause-batch":
			vramPatch["pause_batch"] = *vramPauseBatch
		}
	})
	if len(diskPatch) > 0 {
		patch["disk_guard"] = diskPatch
	}
	if len(vramPatch) > 0 {
		patch["vram_guard"] = vramPatch
	}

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
