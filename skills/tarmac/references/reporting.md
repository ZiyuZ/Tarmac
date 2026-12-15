# In-Job Environment & Reporting Contract

The worker sets these variables for each job.

- `TARMAC_JOB_ID`, `TARMAC_JOB_NAME` and `TARMAC_BATCH_ID` identify the job and batch.
- `TARMAC_RESOURCES` maps visible resource names to absolute node paths as JSON. See [resources](resources.md) for lookup rules. In Python, use `job.resource("imagenet") / "train"`. Missing names raise `KeyError`.
- `TARMAC_PROJECT_RESOURCES_DIR` and `TARMAC_RESOURCES_DIR` are roots for new project and shared caches. In Python, use `job.project_resources_dir` and `job.resources_dir`.
- `TARMAC_OUTPUT_DIR` stores persistent job output available via `tarmac pull`.
- `TARMAC_ARTIFACTS_DIR` holds lightweight files collected at completion. Use the Files tab or `tarmac pull` to retrieve them.
- `TARMAC_REPORT_URL` accepts JSON reports for this execution. Read the value inside the job and keep it out of logs.

## Integrate an existing uv + Python project

Run `tarmac python --help` for SDK signatures and examples. Workers leave `PYTHONPATH` unchanged by default.

**Choose the source directory.** Run `tarmac python vendor <dir>` to generate `<dir>/tarmac.py`. For an entry script such as `train.py`, run `tarmac python vendor .` beside it. For a package, use its source directory, e.g. `tarmac python vendor src/myapp`, and import with `from myapp import tarmac as job`. Check for a name collision first. `tarmac python vendor --update <dir>` updates only an unmodified generated file.

**Instrument the existing script.** The SDK requires Python 3.9+ and reads the job environment automatically. Adapt these sample measurements to the project's own loop.

```python
import tarmac as job

job.message("Training started")
for epoch in job.track(range(1, 11), unit="Epoch"):
    job.metrics({"epoch": epoch, "loss": 1 / epoch})
    job.metrics({"epoch": epoch, "loss": 1.2 / epoch}, phase="val")
job.result({"best_epoch": 10}, conclusion="Validation loss reached 0.12.")
```

**Run the same command locally and on the worker.** Make sure the worker login shell can find uv. Submit from the project root and check that synchronization includes `tarmac.py`, the entry point, `pyproject.toml` and `uv.lock` when present. Exclude `.venv/`. Outside a job, reporting stays disabled while logging and local artifacts still work.

```bash
uv run python train.py
tarmac run -n train -- uv run python train.py
```

Add `-g 1` before `--` for one GPU. For completion notifications, see [callbacks](callbacks.md). Use `tarmac show <job_id>` to check `job.progress.label`, `job.progress.percent` and `metrics_count`. A progress update alone adds no metric or message. Read final values and conclusions with `tarmac result <job_id>`.

**One-off command.** To use the worker's SDK without adding a file to the project, opt in for this job. For a batch, set `inject_python: true` on the individual job.

```bash
tarmac run --inject-python -- uv run python -c 'import tarmac as job; job.metrics({"loss": 0.24})'
```

## Record configuration, progress and results

Use only the calls needed by the job. For one measurement, `job.metrics({"loss": loss})` is sufficient. Pass application data as dictionaries. Use keyword arguments for controls such as `step` and `phase`.

- Call `job.config(mapping)` with a JSON object. The project chooses all fields and nesting. Include settings that help reproduce this run. Exclude secrets, tokens, private URLs and environment dumps. Each new object replaces the entire current configuration, including `{}` to clear it. Earlier objects remain in history.
- The queue and job details show one progress label and a percentage. Use `job.progress(50, label="Validating")`, `job.progress(label="Saving")` or `job.progress(75)`. Supply at least one field. A new label replaces the previous one. Percent ranges from 0 to 100. Omitted fields stay unchanged.
- Only explicit messages such as `job.message("Saved checkpoint")` appear in Messages. Reserve these for milestones worth keeping. Use the progress label for frequent updates.
- `job.track(items)` reports the percentage of completed iterations. Supply any nonempty `unit` to generate a label too. With `unit="Epoch"`, completing 3 of 10 iterations gives `Epoch 3/10` and 30%. For an iterable without a length, supply `total=n` or use a unit alone for a label such as `Epoch 3`. Each loop starts counting at one. On resume, use manual progress if the label should reflect an existing counter.
- For nested loops, track overall progress in the outer loop. The first and last updates bypass the default one-second interval. Use `min_interval=0` to report every iteration. Only normal exhaustion can produce 100%.
- `job.result({"score": score}, conclusion=text)` records final numbers, a conclusion or both. The latest conclusion for this execution wins. The process exit code determines success.

## Choose metric coordinates

Report from rank zero. Pass numeric values directly. At dispatch the controller sets `TARMAC_REPORT_DIGITS` from `report_significant_digits` (default 6, range 3–12, 0 keeps original values). The Python SDK and worker round fractional metrics, results, steps and percentages to this many significant digits. Integer counters, configuration and text stay unchanged. A change applies to future dispatches, including retries.

Use distinct integer steps for closely spaced measurements. Fractional coordinates that round to the same point can merge in charts and comparisons. Keep a full-precision artifact if needed.

| Measurement | Python call |
| --- | --- |
| Once per training pass | `job.metrics({"epoch": epoch, "loss": loss})` |
| Per optimizer update | `job.metrics({"loss": loss}, step=global_step)` |
| Updates within each epoch | `job.metrics({"epoch": epoch, "loss": loss}, step=batch)` |
| No explicit counter | `job.metrics({"loss": loss})` |

Charts use the first coordinate that increases within each phase (epoch, then step), otherwise observation order. Only increasing epoch, step or percent counts as forward movement. See [results](results.md) for progress diagnostics. Changing the label or posting messages alone leaves the last advance time unchanged.

## Interpret metrics and outputs

- Use the same metric key for comparable measurements, e.g. `loss` with `phase="train"` and `phase="val"`. The phase identifies the series. Use `phase="test"` for held-out evaluation and `job.result({"best_epoch": 10})` for final run-level values. The two appear separately. Use validation results to select a checkpoint. Report its actual path only when the script saved one.
- A numbered observation is identified by execution, phase, epoch and step. Split payloads at the same coordinate merge for display, with the last value winning for each key. Never send the same measurement both as `loss` and `train/loss`. Use a group prefix for related measurements or a family such as `AP@1s`, `AP@2s`.
- In combined charts, hover a legend label to preview one line, tap to lock it and tap again to reset. Use the picker to choose which jobs or metrics to compare.
- Users can star metrics, select a primary metric and its direction per project, pin a point, compare linked panels, or switch to the table. In table view, **Transpose table** beside the primary metric puts metrics down the left. Sorting and pinning still apply to observations. The highlighted observation shows values measured together. Individual metric extrema can come from different observations. Display precision is configurable from 1–6 places, default 4. Ranking and CSV use stored values.
- Query `GET /api/jobs/{id}/metrics?attempt=current` for the dashboard's execution. Add `&include_messages=1` or `&after_id=N` as needed. The default is the current attempt. Use `attempt=all` for all recorded attempts. Retried jobs also have a history download in the Results tab. Keep records with unknown execution IDs out of current-run analysis. In batch comparison, the test, latest and run details tables can be transposed. CSV follows the displayed order and orientation at stored precision. Curves export data points for the selected series. Batch comparison reads `GET /api/batches/{id}/metrics-summary` and returns `rows[].phase_metrics[phase][key]` with `value` and the reported coordinates.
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

The accepted top-level fields are `config` (arbitrary JSON object without secrets), `label`, `message` and `conclusion` (text), `step` and `percent` (numbers, percent from 0 to 100), `phase` (defaults to `train`) and `metrics` (finite numeric values). Use `label` for the progress bar and `message` for a history entry. Put `epoch` inside `metrics`. Omit unused fields. Send at least one value besides `phase`. Each configuration is a full replacement. Use the worker's artifacts directory for files.

```bash
curl -fsS --max-time 3 --noproxy '*' "$TARMAC_REPORT_URL" -H 'Content-Type: application/json' \
  -d '{"config":{"epochs":10,"lr":0.0001},"message":"Training started"}'
curl -fsS --max-time 3 --noproxy '*' "$TARMAC_REPORT_URL" -H 'Content-Type: application/json' \
  -d '{"phase":"val","label":"Validating","percent":70,"metrics":{"epoch":7,"loss":0.62,"AP":0.83}}'
curl -fsS --max-time 3 --noproxy '*' "$TARMAC_REPORT_URL" -H 'Content-Type: application/json' \
  -d '{"phase":"test","metrics":{"AP":0.87},"conclusion":"Held-out AP reached 0.87."}'
```
