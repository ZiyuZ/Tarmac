# Cluster capacity, settings and upgrades

```bash
tarmac status                    # nodes, batch counts, syncing/running/collecting jobs
tarmac status <job_id>           # one compact row (flags may follow ID, e.g. -t)
tarmac status --batch <batch_id> # counts and all job IDs, including archived
tarmac status --all              # all unarchived jobs in queue order
tarmac node ls                   # detailed node capacity
```

Check that the target node is enabled, online, unpaused, and has enough free disk. For a queued job, inspect `queue_reasons` via `tarmac diagnose <job_id>`.

- **GPU selection**: evaluated per card. The scheduler skips unassigned cards whose external VRAM exceeds `external_gpu_busy_percent` (default `50`, `0` disables). Cards without valid telemetry report `vram_capacity_pending`. Use `--min-vram 16384` for a per-card free-VRAM floor instead of altering cluster policy for one job.
- **Job VRAM guard** defaults to 90% of one assigned GPU for 30 seconds on new GPU dispatches. It stops the job without automatic retries and pauses the batch by default. Usage includes other applications on that GPU.
- **Telemetry errors**: a node with `gpu_probe_error` stays online for CPU jobs and running work, while new GPU jobs wait for fresh samples.
- **Reconnection & upgrades**: pausing preserves worker connections and holds new dispatches; explicitly stopped nodes stay stopped until `tarmac node start <node_id>`. Worker compatibility uses `protocol_version` (independent of release number). Managed local/SSH workers with matching protocol drain before restarting on upgrade; direct workers are upgraded on their own host. After upgrading the CLI, refresh this guide with `tarmac skill install`.

## Queue, node, notifier and settings control

```bash
tarmac cancel <job_id>
tarmac cancel --batch [--archive] <batch_id>        # cancel remaining jobs, optionally archive
tarmac requeue <job_id>                             # stop active job and return to queue (yield to waiting jobs)
tarmac restart <job_id>                             # stop active job, re-sync latest code, restart immediately without re-queuing
tarmac retry <job_id>                               # terminal jobs only
tarmac reorder --front <job_id>                     # one job across all batches
tarmac reorder --within-batch --front <job_id>      # keep other batches in place
tarmac reorder --batch --front <batch_id>           # preserve batch order
tarmac pause <batch_id> / tarmac resume <batch_id>
tarmac archive <batch_id> / tarmac unarchive <batch_id>
tarmac archive --completed                          # archive all finished batches

tarmac node add --id <id> --kind direct --url http://host:7701 --password <pwd>
tarmac node start|stop|pause|resume|default|rm <node_id>

tarmac notifier ls [-t]
tarmac notifier test <name>
tarmac notifier rm <name>
tarmac notifier install orca

tarmac service status
tarmac service start|stop|restart server|worker
tarmac service logs server|worker [-f] [-n 100]     # Linux (journalctl)
```

### Cancellation notifications

- `tarmac cancel <job_id>` returns `status: "cancelled"` immediately for queued jobs or `status: "cancelling"` (`id` and `job_id` set) for running jobs—wait until terminal via `tarmac status <job_id>` before retrying.
- CLI cancellations identify themselves using the same rules as `--notify-self` (or `TARMAC_NOTIFY_REF`). Matching the batch recipient suppresses callbacks for that cancellation and its blocked dependents.
- Manual web cancellations are silent by default; toggle with `tarmac settings --notify-on-web-cancel=true|false`.

### Controller settings (`tarmac settings`)

Run `tarmac settings` to inspect all controller settings. Change them only when explicitly requested:

```bash
tarmac settings --default-max-retries 2             # 0–10
tarmac settings --default-on-failure continue       # continue|stop_batch
tarmac settings --default-notify-on smart           # smart|batch_only|every_job|failure_only|none
tarmac settings --default-notify-debounce 30        # seconds (0–600)
tarmac settings --notify-on-web-cancel=false
tarmac settings --notify-ttl-minutes 30             # 1–1440
tarmac settings --report-digits 6                   # 0 (original) or 3–12
tarmac settings --artifact-max-mb 100               # 1–2048
tarmac settings --auto-archive-hours 72             # 0 (off), 24, 72, 168
tarmac settings --auto-purge-days 0                 # 0 (off), 7, 30, 90
tarmac settings --cancel-grace-seconds 5            # 1–120
tarmac settings --external-gpu-busy-percent 50      # 0 (off) or 1–100
tarmac settings --restrict-writes=true              # Linux Landlock: allow writes only to output, temp, and managed resource dirs
tarmac settings --sample-interval 30                # 5, 10, 30, 60
tarmac settings --usage-retention-hours 72          # 1–168
```

Per-device browser view layout (`metricsView`, table transpose, sort) and light/dark overrides stay local to each browser; controller-level `ui` fields (palette, saved filters, per-project favorite/primary metrics, display decimals, EMA) sync across devices.

## Retention and permanent deletion

Temporary batches (`--ephemeral` / `--ttl`) archive on success/cancel and delete automatically when due, even if global `--auto-purge-days` is `0`. Active dependents and pending notifications defer deletion.

- **Preview first**: `tarmac purge --dry-run -t <batch_id> [...]`. Offline workers can make estimates incomplete. If `history_gaps` is reported, explain the recorded vs. expected attempts before proceeding.
- **Delete with explicit authorization**: `tarmac purge --yes <batch_id> [...]` works on any finished batch (active or archived), or `--archived` only when authorized to remove **all** archived batches.
- **Forced delete exception**: only when a blocked preview returns `force_token` and the user explicitly approves skipping unrecorded history, run `tarmac purge --force --yes <batch_id>` for that single archive.
- **Verify outcomes**: read `batches[].status` even on nonzero exit (`blocked` = not started, `pending` = will retry automatically, `deleted` = worker outputs and DB records fully cleared). Project resources and shared workspaces are never deleted by job purges.
