# Results and diagnostics

```bash
tarmac show <job_id>                     # status, failure reason, directories and sync mode
tarmac logs --tail 40 <job_id>           # recent output (-f to follow)
tarmac pull -o ./out <job_id> [subpath]  # download artifacts or output files
```

## Read and compare results

Flags may appear before or after positional IDs. These commands return JSON by default (pass `-t` for text).

```bash
tarmac result <job_id>                    # current execution, latest values and per-metric best
tarmac result <batch_id>                  # counts and one row per job
tarmac compare <batch_id>                 # at least two jobs
tarmac compare --baseline <a> <a> <b>     # IDs can span batches
tarmac compare --objective val/loss --goal min <batch_id>
tarmac diagnose <job_id>
tarmac logs --list-attempts <job_id>          # completed executions, newest first
tarmac logs --attempt 1 --tail 40 <job_id>    # first execution only
tarmac logs --tail 40 --level ERROR <job_id>
tarmac logs --logger train --tail 10 -f <job_id>
```

- After a retry, inspect `tarmac logs --list-attempts <job_id>` for each execution's node, status, exit code, failure reason and `log_available`. Older archives may have a log without metadata. Missing fields are unknown. Use `--attempt N` (starting at 1) to read that execution. Combine it with `--tail`, `--level` or `--logger`. Only the current stream supports `-f`. The HTTP routes are `GET /api/jobs/{id}/attempts`, `GET /api/jobs/{id}/logs?attempt=N`, and `GET /api/jobs/{id}/metrics?attempt=current|all|N`.
- Read the status, conclusion and any failure first. Single-job results list artifacts. Use `result --full` or `compare --full` for reported configuration, batch artifact lists and all metric summaries. Failed runs may contain partial results. Measurements, configuration and conclusion cover the current execution only. The output directory persists across retries. A collected artifact may already exist from a previous attempt, so use distinct filenames or overwrite it deliberately.
- `phase_metrics` holds the last value per key and phase. `best` holds individual extrema for metrics with known directions, excluding final test and summary values unless explicitly selected. Use `--objective phase/key` with `result` or `compare` to get all measurements from one `best_observation`. Supply `--goal min|max` for custom keys or to override the direction. Dashboard preferences are shared by the controller and do not affect CLI results. No matching observations across all selected jobs returns an error.
- `winners` ranks the latest values. `objective_winner` ranks each run's best observation. Both rank successful jobs only and preserve ties. Request numeric differences with `--baseline <job_id>`. With `--objective`, the compact output focuses on the selected observation. Use `--full` for all differences, including configuration keys. The full comparison defaults to the first row as baseline. Percent changes divide by the absolute baseline and are omitted for zero. Check `changed_config_keys` before attributing an improvement.
- HTTP endpoints return full reports by default. Add `compact=1` for the CLI summary on result and comparison requests. Endpoints are `GET /api/results/{id}`, `GET /api/compare?id={batch}` or `GET /api/compare?id={a}&id={b}&baseline={a}`, and `GET /api/jobs/{id}/diagnose`. Pass `objective` and `goal` as query parameters. Log filters use `GET /api/jobs/{id}/logs?tail=40&level=ERROR`. Tail counts matching lines. Logger matches the exact SDK logger or Loguru module name. Severity on plain text is heuristic. For an oversized record, read the unfiltered stream.

## Diagnose a slow run

- Run `tarmac diagnose <job_id>` for queue reasons, node and GPU errors, heartbeat age, current execution activity, progress age, recent errors and exit evidence where available. Inspect `job.progress` and node telemetry. `updated_at` is the last report. Compare counts only within the same `execution_id` and `stage_index`. A new stage can restart at zero or resume at a checkpoint. `advanced_at` records stage entry or an increase in `current`. Metrics, messages and repeated values leave the timer unchanged. `stage_eta_sec` estimates time remaining at the last advance using only work observed in this visit. Completed stages cannot trigger a stall warning. The controller aligns new reports, execution times and node samples to its own clock using each worker heartbeat.
- The queue flags unchanged progress after roughly three typical intervals, bounded to 5–60 minutes. Check heartbeat freshness, logs and process activity. A warning alone does not establish a hung job. Without explicit progress, describe the available signals and leave progress unknown.
- During `collecting` the process has exited. A failed final metrics read is retried before the worker is acknowledged. Inspect `exit_code`, `failure_reason` and artifacts before considering a rerun.
