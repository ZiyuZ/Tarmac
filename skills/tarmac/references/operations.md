# Cluster capacity and upgrades

```bash
tarmac status                    # nodes, batch counts, syncing/running/collecting jobs
tarmac status <job_id>           # one compact row, including queued and terminal states
tarmac status --batch <batch_id> # counts and all job IDs for this batch, even if archived
tarmac status --all              # all unarchived jobs in queue order
tarmac node ls                   # detailed node capacity
```

Check that the node is enabled, online, unpaused and has enough free disk. For a queued job read `queue_reasons` from `tarmac diagnose <job_id>`.

- GPU capacity is checked per card. The controller skips unassigned cards above `external_gpu_busy_percent` (default 50, 0 disables the check). If capacity is unknown, the card reports `vram_capacity_pending` and the job can wait with reason `vram_capacity`. Use `--min-vram 16384` for a job needing 16 GiB free on each card. Avoid changing the cluster policy for a single job.
- A node can stay online with `gpu_probe_error`. New GPU jobs wait for fresh telemetry. CPU jobs and existing runs can continue.
- After a controller restart, verify automatic reconnection with `tarmac node ls`. Pausing preserves the connection and stops new dispatches. Explicitly stopped nodes stay stopped until `tarmac node start <node_id>`.
- Before upgrading, back up the database and check retry budgets. Worker compatibility depends on the protocol number, which is independent of the Tarmac release. Direct workers can connect across releases with a matching protocol. If the protocol differs or is missing, upgrade and restart the direct worker on its host.
- When a managed local or SSH worker needs an update and its protocol matches, the controller stops sending new jobs, waits for the worker's running and queued jobs to finish, and collects their results before restarting it. A different or missing protocol number triggers an immediate restart. Interrupted jobs follow their retry policy. Check `tarmac diagnose <job_id>` before requeuing to avoid duplicate runs.

After a CLI upgrade, refresh the agent guide with `tarmac skill install`. Projects with a vendored SDK keep their own copy. Stage reporting requires worker protocol 3. Check the target worker before refreshing the project copy with `tarmac python vendor --update <dir>`. See [reporting](reporting.md) for examples.

## Queue, Node & Service Control

Check the local CLI with `tarmac version` and the connected controller with `GET /api/version`. For an explicit request to archive all finished batches, use `tarmac archive --completed`. This immediately archives every nonempty batch with only terminal jobs (including failures, cancellations and blocked jobs). Use `tarmac archive <batch_id>` for a specific batch.

For an authorized cancellation, read the result of `tarmac cancel <job_id>` directly. If it returns `cancelling`, check `tarmac status <job_id>` until terminal before retrying. The CLI uses the same identity as `--notify-self` (Orca, Paseo or an explicit `TARMAC_NOTIFY_REF`). An exact match with the batch destination suppresses callbacks for this cancellation and its blocked dependents in the same batch. Other results still follow the batch policy. If you supplied a custom self-target when submitting, use the same `TARMAC_NOTIFY_REF=name:target` for the cancel command. Never set this to another agent's identity.

Web cancellations are silent by default, including blocked dependents in the same batch. Enable `notify_on_web_cancel` to apply the batch notification policy to manual web cancellations. CLI cancellation behavior is independent of this switch.

Use `tarmac pause <batch_id>` to hold future dispatches for a batch. Jobs already sent to a worker (including its local queue) continue. Appends and retries wait with `batch_paused`. The pause survives restarts. You can reorder pending jobs during a pause. Use `tarmac resume <batch_id>` to resume in the current order. Verify `batch.paused` with `tarmac show <batch_id>`.

For a queue change, verify the IDs with `tarmac status --batch <batch_id>` or `tarmac status --all` and choose the requested scope. A batch move affects only jobs currently awaiting dispatch (`queued` with no `execution_id`). It preserves dependencies and running work. Use `--back` for the end of the queue. Single jobs also support `--up`, `--down` and `--pos N` (zero-based within the chosen scope). If a queued job already has an execution ID, an unscoped single-job move acts on that worker's local queue.

Use `tarmac settings` to inspect `default_max_retries`. Only on request, set it with `tarmac settings --default-max-retries N` (0–10). It affects new submissions. For an individual job use `tarmac edit --retries N <job_id>`.

Read `GET /api/settings` for the controller-wide archive policy. Change it only on request. Send `PUT /api/settings` with `{"auto_archive_hours":72}` for 3 days. Valid hours are 0 (off, the default), 24, 72 and 168. The controller checks on startup, on policy changes and every minute. Enabling it can archive existing batches immediately. The timer starts at the last job's completion or the last restore, whichever came later. A successful append or retry restores the batch automatically. Archiving preserves all logs and artifacts.

```bash
tarmac cancel <job_id>
tarmac retry <job_id>                    # terminal jobs only
tarmac reorder --front <job_id>                 # one job across all batches
tarmac reorder --within-batch --front <job_id>  # leave other batches in their slots
tarmac reorder --batch --front <batch_id>       # keep the batch's current order
tarmac archive <batch_id>
tarmac unarchive <batch_id>
tarmac node add --id <id> --kind direct --url http://host:7701 --password <pwd>
tarmac node start|stop|pause|resume <node_id>

tarmac service status
tarmac service start|stop|restart server|worker
tarmac service logs server|worker [-f] [-n 100]   # Linux (journalctl)
```

`GET /api/settings` includes `ui`. Send only changed fields to `PUT /api/settings`. For example, `{"ui":{"metricsView":"table","sort":{"key":"","ascending":true}}}` sorts the coordinate column ascending. The controller shares theme, language, chart layout, precision, table orientation (`metricsTransposed` for a job and `comparisonTransposed` for a batch), sorting, project metrics and saved filters across browsers. Change these only when requested. Set `palette` to `default`, `tokyo` or `one`. Switching `theme` between `light` and `dark` keeps the selected palette family. Keep secrets out of saved filters.

Temporary batches have their own deadline even when global auto-delete is off. The controller checks due archives every minute and on restart. Active dependents and pending notifications defer deletion. Cleanup still requires verification of worker storage.

### Permanently delete batches

The web app also offers direct deletion for active batches whose jobs are all cancelled. The CLI purge command requires archived batches.

- Use `tarmac purge --dry-run <batch_id> [<batch_id> ...]` to inspect the scope and known file sizes. A preview error can mean a worker was unreachable and the estimate is incomplete. If a blocked batch returns `history_gaps`, report the affected jobs and their recorded and expected attempt counts. Missing executions may have written files on other workers.
- Only with explicit authorization for permanent deletion, run `tarmac purge --yes <batch_id> [<batch_id> ...]`. Use `--archived` instead of IDs only when authorized to delete **every** archived batch. Each invocation selects the current archives. For a reviewed subset use its exact IDs.
- If a blocked preview returns `force_token`, explain that unrecorded files may remain. Only with explicit approval for that exception, run `tarmac purge --force --yes <batch_id>` for one archive. This still requires worker verification of every known output and no active dependents. Automatic and bulk cleanup never initiate forced deletion.
- Read `batches[].status` even on nonzero exit. `blocked` means deletion could not start. `pending` means cleanup will retry automatically and some files may already be gone. Only `deleted` confirms that the controller and workers have cleared the job files and the controller has removed the records. Project files and shared workspaces are preserved.
- If storage verification fails, reconnect the original worker data directory and owner. A reused node name or an empty path on another machine cannot confirm deletion. Never clear database records manually to bypass this check.
- Change automatic deletion only on request via `PUT /api/settings` with `{"auto_purge_days":30}`. Choose 0 (default, off), 7, 30 or 90 days since archival. Already eligible archives can be deleted immediately. Turning the policy off leaves pending deletions in progress. For archives that predate this feature, the retention period starts at upgrade.
