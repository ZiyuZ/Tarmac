# In-Job Environment & Reporting Contract

The worker sets these variables for each job.

- `TARMAC_JOB_ID`, `TARMAC_JOB_NAME` and `TARMAC_BATCH_ID` identify the job and batch.
- `TARMAC_OUTPUT_DIR` stores persistent job output available via `tarmac pull`.
- `TARMAC_ARTIFACTS_DIR` holds lightweight files collected at completion. Use the Files tab or `tarmac pull` to retrieve them.
- `TARMAC_REPORT_URL` accepts JSON reports for this execution. Read the value inside the job and keep it out of logs.

## Integrate an existing uv + Python project

Run `tarmac python --help` for SDK signatures and examples. Workers leave `PYTHONPATH` unchanged by default.

**Choose the source directory.** Run `tarmac python vendor <dir>` to generate `<dir>/tarmac.py`. For an entry script such as `train.py`, run `tarmac python vendor .` beside it. For a package, use its source directory, e.g. `tarmac python vendor src/myapp`, and import with `from myapp import tarmac as job`. Check for a name collision first. `tarmac python vendor --update <dir>` updates only an unmodified generated file.

**Instrument the existing script.** The SDK requires Python 3.9+ and reads the job environment automatically. Adapt these sample measurements to the project's own loop.

```python
import tarmac as job

for epoch in job.track(range(1, 11)):
    job.metrics({"epoch": epoch, "loss": 1 / epoch})
    job.metrics({"epoch": epoch, "loss": 1.2 / epoch}, phase="val")
job.result({"best_epoch": 10}, conclusion="Validation loss reached 0.12.")
```

**Run the same command locally and on the worker.** Make sure the worker login shell can find uv. Submit from the project root and check that synchronization includes `tarmac.py`, the entry point, `pyproject.toml` and `uv.lock` when present. Exclude `.venv/`. Outside a job, reporting stays disabled while logging and local artifacts still work.

```bash
uv run python train.py
tarmac run -n train -- uv run python train.py
```

Add `-g 1` before `--` for one GPU. For completion notifications, see [callbacks](callbacks.md). Use `tarmac show <job_id>` to check progress and `metrics_count`, then `tarmac result <job_id>` for final values and conclusions.

**One-off command.** To use the worker's SDK without adding a file to the project, opt in for this job. For a batch, set `inject_python: true` on the individual job.

```bash
tarmac run --inject-python -- uv run python -c 'import tarmac as job; job.metrics({"loss": 0.24})'
```

## Record configuration, progress and results

Use only the calls needed by the job. For one measurement, `job.metrics({"loss": loss})` is sufficient. Pass application data as dictionaries. Use keyword arguments for controls such as `step` and `phase`.

- Call `job.config(mapping)` with a JSON object. The project chooses all fields and nesting. Include settings that help reproduce this run. Exclude secrets, tokens, private URLs and environment dumps. Each new object replaces the entire current configuration, including `{}` to clear it. Earlier objects remain in history.
- Use `job.progress(50, message="Validating")` for progress or `job.progress(message="Validating")` for a stage change alone. Send final values and a written finding together with `job.result({"score": score}, conclusion=text)`. Either part can be omitted. The latest conclusion for this execution wins. The process exit code determines success.
- `job.track(items)` yields the original items and updates percent after each completed loop body. For an iterable without a length, pass `total=n` or select `unit="epoch"` or `unit="step"`. An explicit unit sends a count starting at one, independent of item values. Percent requires a known total. Only normal exhaustion can produce 100%. The first and last updates bypass the default one-second interval. Use `min_interval=0` to report every iteration.
- When the loop already supplies an epoch or step to `job.metrics`, keep `track` in percent-only mode. If resuming from a checkpoint, preserve the training script's own counter. For nested loops use the outer loop for overall percent.

## Choose the reporting frequency

Choose the progress unit in the reporting script. The queue and job header have one position label. Use Epoch when counting training passes, Step when counting optimizer updates or general work units, or percent alone when no count is useful. Keep that choice consistent across phases. For per-epoch training, do not send the epoch number as `step`. Tarmac does not infer a unit from logs or the task name.

Use the smallest coordinate set that describes the measurement. Send numeric values at full precision, once from rank zero. Throttle frequent updates.

| Training loop | Python call | What the user sees |
| --- | --- | --- |
| Once per pass over the dataset | `job.metrics({"epoch": epoch, "loss": loss})` | Epoch |
| Per optimizer update | `job.metrics({"loss": loss}, step=global_step)` | Step |
| Updates numbered within each epoch | `job.metrics({"epoch": epoch, "loss": loss}, step=batch)` | Observation order if steps reset, with both original counters |
| No explicit counter | `job.metrics({"loss": loss})` | Observation order |
| Progress only | `job.progress(epoch=3, total=10)` or `job.progress(step=3, total=10)` | Epoch 3 or Step 3 with 30% |
| Percentage only | `job.progress(45)` | 45%, preserving the last position if any |

Choose one count for `progress()`. When measuring multiple steps within a training pass, `metrics({"epoch": epoch, "loss": loss}, step=step)` can supply both. The progress label shows the epoch. Charts use the first coordinate that increases within each phase (epoch, then step), otherwise observation order. With HTTP use `{"metrics":{"epoch":3},"percent":30}` or `{"step":3,"percent":30}`.

## Interpret metrics and outputs

- Use the same metric key for comparable measurements, e.g. `loss` with `phase="train"` and `phase="val"`. The phase identifies the series. Use `phase="test"` for held-out evaluation and `job.result({"best_epoch": 10})` for final run-level values. The two appear separately. Use validation results to select a checkpoint. Report its actual path only when the script saved one.
- A numbered observation is identified by execution, phase, epoch and step. Split payloads at the same coordinate merge for display, with the last value winning for each key. Never send the same measurement both as `loss` and `train/loss`. Use a group prefix for related measurements or a family such as `AP@1s`, `AP@2s`.
- In combined charts, hover a legend label to preview one line, tap to lock it and tap again to reset. Use the picker to choose which jobs or metrics to compare.
- Users can star metrics, select a primary metric and its direction per project, pin a point, compare linked panels, or switch to the table. In table view, **Transpose table** beside the primary metric puts metrics down the left. Sorting and pinning still apply to observations. The highlighted observation shows values measured together. Individual metric extrema can come from different observations. Display precision is configurable from 1–6 places, default 4. Ranking and CSV use raw values.
- Query `GET /api/jobs/{id}/metrics?attempt=current` for the dashboard's execution. Add `&include_messages=1` or `&after_id=N` as needed. The default is the current attempt. Use `attempt=all` for all recorded attempts. Retried jobs also have a history download in the Results tab. Keep records with unknown execution IDs out of current-run analysis. In batch comparison, the test, latest and run details tables can be transposed. CSV follows the displayed order and orientation with full precision. Curves export data points for the selected series. Batch comparison reads `GET /api/batches/{id}/metrics-summary` and returns `rows[].phase_metrics[phase][key]` with `value` and the reported coordinates.
- Include `&include_messages=1` to get standalone configuration snapshots, messages and conclusions. Reports are in ascending ID order. Read the last occurrence of each field in the selected execution.
- Read `job.job_id`, `job.job_name`, `job.batch_id`, `job.output_dir` and `job.artifacts_dir`. Both directories are pathlib paths. Use `job.artifact("results/score.json")` to obtain a path inside the artifacts directory with parents created. Write to it directly, e.g. `job.artifact("notes.txt").write_text(text, encoding="utf-8")`, or copy an existing file with `shutil.copyfile(source, job.artifact("plots/loss.png"))`. Keep large checkpoints in durable storage.

## Confirm Python delivery

- Module-level reporting uses one background thread and a queue of 64 reports per process. `True` means accepted into the queue. Adjacent progress-only updates with matching fields can coalesce. Metrics, messages, configuration, conclusions and 100% updates remain separate. A full queue waits up to two seconds for space and then returns `False`.
- Check `job.flush(timeout=5)` before an important handoff. It returns `False` on timeout or any enqueue or transport failure since the previous completed flush. Timing out leaves pending reports queued. Normal exit attempts to flush for up to five seconds. A forced exit can lose pending reports. Forked children start with an empty queue. In distributed jobs, report only from rank zero.
- Without `TARMAC_REPORT_URL`, module reports and `flush` return `False` and start no thread. Iteration, logging and local artifacts work offline.

## Structured logs

Keep plain stdout/stderr for existing text logs. Write structured records to stdout, one JSON object per line. Logs work without `TARMAC_REPORT_URL`.

```python
import tarmac as job

job.log("epoch finished", {"epoch": 7, "loss": 0.62}, logger="train")
job.log("retry", {"attempt": 2}, level="WARNING", logger="train")
```

Any language can emit the same record directly to stdout.

```json
{"tarmac_log":1,"time":"2026-04-20T09:10:00Z","level":"WARNING","logger":"train","message":"retry","fields":{"attempt":2}}
```

Use the number `1` for `tarmac_log`. Supply `time` as an RFC 3339 string with a time zone (`Z` or an offset such as `+08:00`). `level`, `logger` and `message` are required strings. `fields` is an optional object. Use a JSON library to escape quotes, backslashes and embedded newlines. Disable pretty-printing and log prefixes so each line starts with `{`.

The Logs tab wraps long records, including plain stdout and stderr. Hover or tap the time or module to see the full timestamp and source. The viewer colors assignments, numbers, booleans and quoted strings in messages and skips blank lines. This styling is visual only. Use the raw view for the original text and blank lines. You can search across fields. Timestamped Loguru lines of the form `2026-04-20 09:10:00.000 +08:00 | INFO | train.module:fit:12 - started` also support level and logger filters. The logger is `train.module` here. Use tagged JSON for explicit fields or multiline messages. Each JSON record occupies one physical line on stdout. Do not manually wrap long records.

## HTTP reporting for any language

For non-Python jobs, POST one JSON object per request to `$TARMAC_REPORT_URL` using `Content-Type: application/json`. Bypass proxies for this local endpoint. Set a timeout, check for a 2xx response and keep optional telemetry failures visible in logs.

The accepted top-level fields are `config` (arbitrary JSON object without secrets), `message` and `conclusion` (text), `step` and `percent` (numbers, percent from 0 to 100), `phase` (defaults to `train`) and `metrics` (finite numeric values). Put `epoch` inside `metrics`. Omit unused fields. Send at least one value besides `phase`. Each configuration is a full replacement. Use the worker's artifacts directory for files.

```bash
curl -fsS --max-time 3 --noproxy '*' "$TARMAC_REPORT_URL" -H 'Content-Type: application/json' \
  -d '{"config":{"epochs":10,"lr":0.0001},"message":"training"}'
curl -fsS --max-time 3 --noproxy '*' "$TARMAC_REPORT_URL" -H 'Content-Type: application/json' \
  -d '{"phase":"val","percent":70,"metrics":{"epoch":7,"loss":0.62,"AP":0.83}}'
curl -fsS --max-time 3 --noproxy '*' "$TARMAC_REPORT_URL" -H 'Content-Type: application/json' \
  -d '{"phase":"test","metrics":{"AP":0.87},"conclusion":"Held-out AP reached 0.87."}'
```
