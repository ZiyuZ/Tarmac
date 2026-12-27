# Troubleshooting and retention

[Documentation](README.md) · [Jobs and batches](jobs.md) · [简体中文](operations.zh-CN.md)

`tarmac status -t` shows nodes, unarchived batch counts and jobs currently syncing, running or collecting results. Use `tarmac status -t --batch <batch_id>` to find queued or finished jobs, including those in an archived batch. Use `--all` to list all unarchived jobs.

For a quick check, `tarmac status <job_id>` returns a single entry in `jobs`. Use `tarmac show <job_id>` for execution details and `tarmac show --batch <batch_id>` for batch settings. Add `--full` to `show` or `history` only when you need commands and environment values. These can contain secrets.

## A job stays queued

```sh
tarmac diagnose <job_id>
tarmac node ls -t
```

Check `queue_reasons`. With automatic placement, each candidate can have a different reason.

| Reason | What to check |
| --- | --- |
| `dependency` | Check upstream jobs. A final upstream failure can leave dependents in the terminal state `blocked`. |
| `workspace` | Another job holds the target directory on this node. Sync or execution can reserve it even when GPUs are free. |
| `no_node`, `tags` | Check the node ID and all required tags. |
| `disabled`, `paused`, `offline`, `upgrading` | Check availability, connection and upgrade status under **Nodes**. |
| `disk`, `disk_probe` | Check guard limits, `--min-disk` and monitored paths. Check the worker version if readings stay pending. |
| `gpu_probe`, `vram_capacity` | Check `nvidia-smi` and probe errors. An online worker may lack valid memory samples. |
| `gpu_count`, `gpu_busy`, `external`, `vram`, `vram_limit` | Check card count, reservations, external memory usage and free memory per card. |

## Disk space guard

Enabled by default. Use **Settings → Scheduling & Execution** or `tarmac settings --disk-guard=true --disk-guard-min-free-gb 10 --disk-guard-pause-batch=true`. Dispatch stops below **10 GiB** free on the workspace, output or additional disks and resumes when space recovers. Per-job `--min-disk` still applies.

Under **Nodes → Edit → Advanced settings**, override the minimum for all monitored paths on a node or leave it blank to inherit the global value. Overrides only apply when the global guard is enabled. Use `tarmac node add --disk-guard-min-free-gb 2` when creating a node from the CLI.

For additional paths, enter absolute directories on the worker, one per line. For WSL, include the mounted Windows volume hosting the virtual disk, such as `/mnt/e`. An unreadable path produces a warning. Tarmac never mounts drives. Check `disk_spaces` in `tarmac node ls`. Upgrade direct workers manually.

Linux workers use settings captured at dispatch. Every two seconds they check free space and process group writes. After **16 MiB** of writes under low space the worker kills the job. A `disk_guard` failure skips automatic retries and follows the VRAM guard notification and batch pause rules below. Investigate the writer and free space before retrying or resuming. Writes count across disks, so unrelated checkpoint writes can trigger a stop. Sampling cannot prevent all bursts. Other operating systems only enforce admission checks.

## Job VRAM guard

The guard is on by default. Changes under **Settings → Scheduling & Execution** apply to newly dispatched GPU jobs. The worker reuses existing GPU samples. When any assigned GPU uses at least **90%** of its memory for **30 seconds**, the worker kills the job. Set the limit from 1 to 100% and the duration from 5 to 3600 seconds. Each GPU has its own timer. A dip or missing sample resets the timer. Check job activity or `tarmac diagnose <job_id>` for time above the limit.

The threshold counts all memory in use on the GPU. Other applications and framework preallocation can trigger it. The external GPU busy threshold applies independently before dispatch.

A trip fails the job with `failure_kind=vram_guard` and skips automatic retries. Configured recipients receive an alert without waiting for smart debounce or batch completion, including under `batch_only`. The `none` policy stays silent. By default the guard pauses dispatch for the batch, overriding `stop_batch`. Other running jobs continue and downstream dependencies still follow normal blocking rules. Disabling **Pause batch on trigger** restores the usual batch failure policy. After reducing the training batch size or resolving memory growth, use `tarmac retry <job_id>` and, if paused, `tarmac resume <batch_id>`.

## Progress stops or a job fails

```sh
tarmac show <job_id>
tarmac logs --tail 40 <job_id>
tarmac logs --list-attempts <job_id>
tarmac logs --attempt 1 --tail 40 <job_id>
```

- **Running**. Compare heartbeats, process activity and logs in `diagnose`. Progress advances when the stage name changes, the count increases or a positive count resets to zero. Metrics and messages leave this timer unchanged. Completed stages do not trigger stall warnings.
- **Collecting**. The process has exited and the controller is gathering results. Check connectivity and the exit code.
- **Failed**. Read `failure_reason` and `sync_summary`. Exit 137 can indicate a forced termination. Check system logs before concluding that memory ran out.

Cancel with `tarmac cancel <job_id>`, or stop all remaining jobs in a batch with `tarmac cancel --batch [--archive] <batch_id>` (or **Cancel remaining** in the batch **…** menu). If it returns `cancelling`, check `show` until the job reaches a terminal state. To yield a running or syncing job's GPU and return it to the queue so higher- or equal-priority waiting jobs can run first, use `tarmac requeue <job_id>` (or **Stop → Stop & requeue** in the web UI); downstream dependents stay waiting and no cancel notification is sent. To apply updated code to a running or syncing job without waiting in the queue again, use `tarmac restart <job_id>` (or the **Restart** button in the web UI): it stops the active execution, re-syncs the latest workspace files, and immediately starts a new attempt ahead of queued jobs while keeping downstream dependents waiting and attempt history intact. After checking for automatic retries, use `tarmac retry <job_id>` to rerun a terminal job. Save any files you need first because attempts share the output directory.

## Temporary jobs

Use `tarmac run --ephemeral -- ./check.sh` for a disposable check, or `tarmac submit --ttl 2h checks.yaml` for a custom retention window. The whole batch is archived once every job succeeds or is cancelled. After one hour by default, cleanup permanently removes its records, logs and outputs. Failed or blocked batches are kept. This policy works even when global cleanup is disabled.

Hover or tap **Temporary** for the retention window or deadline. Use batch settings or `tarmac edit --batch --ttl 0 <batch_id>` before cleanup starts to return to global retention. Restoring the batch also clears its temporary policy. Retries and appends keep the policy and reset the clock.

## Archive and permanent deletion

`tarmac archive <batch_id>` moves a finished batch out of the active list and preserves its files and records. Restore it with `tarmac unarchive <batch_id>`. Archiving alone frees no job storage.

Any finished batch (active or archived, with no running or queued jobs and no active dependents) can be permanently deleted directly from the batch **…** menu or with `tarmac purge <batch_id>` after preview and confirmation.

1. Copy results you need outside the job directory. Preview IDs and known sizes with `tarmac purge --dry-run -t <batch_id>`. Offline workers can leave estimates incomplete.
2. For permanent deletion, run `tarmac purge <batch_id>` and type `yes` in the terminal. You can list several IDs. The `--archived` option selects every batch archived at execution time.
3. Check each status. `blocked` means deletion could not start. `pending` means cleanup will retry and some files may already be gone. Only `deleted` confirms removal of logs, artifacts, job outputs and database records. Project files and shared workspaces remain.

If a node moves, reconnect its original storage to verify deletion. Reusing the node name cannot establish that the original files are gone.

**Settings → Data, Artifacts & Retention** and **Danger zone** (or `tarmac settings --auto-archive-hours` / `--auto-purge-days`) configure automatic archiving and deletion separately. Automatic deletion defaults to off. Choose 7, 30 or 90 days after archival. Enabling it can delete eligible batches immediately. Automatic deletion waits for pending notifications to finish and rechecks the retention deadline before starting. Turning the policy off leaves pending cleanup in progress. Inspect managed disk usage under **Resources → Storage**.
