# In-Job Environment & Reporting Contract

The worker injects these environment variables into every job process:

- `TARMAC_JOB_ID`, `TARMAC_JOB_NAME`, `TARMAC_BATCH_ID`, `TARMAC_EXECUTION_ID`, `TARMAC_ATTEMPT`: job and attempt identifiers (`job.job_id`, `job.job_name`, `job.batch_id`, `job.execution_id`, `job.attempt`).
- `TARMAC_NODE_ID`, `TARMAC_PROJECT`, `TARMAC_GPUS`, `TARMAC_TMPDIR`: host runtime context (`runtime.node_id`, `runtime.project`, `runtime.gpus`, `runtime.tmp_dir`). `TARMAC_TMPDIR` is an isolated scratch directory under the worker data directory that is removed when the execution exits.
- `TARMAC_RESOURCES`: JSON object mapping visible resource names to absolute node paths (see [resources](resources.md)). In Python, use `resources.path("imagenet") / "train"` or `resources["imagenet"]` (missing names raise `KeyError`; `resources.get("imagenet")` returns `None`).
- `TARMAC_PROJECT_RESOURCES_DIR` and `TARMAC_RESOURCES_DIR`: writable roots for project-scoped and node-shared caches (`resources.project_dir`, `resources.shared_dir`).
- `TARMAC_OUTPUT_DIR`: persistent job output directory (`job.output_dir`, `job.output(relpath)`; retrievable via `tarmac pull`, reused across retries).
- `TARMAC_DEPS`: JSON object mapping succeeded upstream dependency job names (from `--after` / `depends_on`) on the same execution node to their absolute output directories (`job.dep_output(name)`, `job.dep_names()`).
- `TARMAC_ARTIFACTS_DIR`: lightweight deliverables auto-collected on completion (`job.artifacts_dir`, `job.artifact(relpath)`; capped by `artifact_max_mb`, default 100 MB).
- `TARMAC_REPORT_URL`: per-execution local worker endpoint (`http://127.0.0.1:<port>/report/<exec_id>?token=...`) injected into each job process. It is already bound to this exact attempt (no job ID field is needed in the payload) and must **never be printed to logs**.
- `TARMAC_REPORT_DIGITS`: significant digits configured at dispatch (`0` = original, default `6`).
- `TARMAC_REPORT_BATCH`: set to `1` when the worker accepts JSON array report batches.

## Integrate Python SDK (zero-dependency, Python 3.9+)

Run `tarmac python --help` for exact signatures. Workers leave `PYTHONPATH` unchanged by default.

1. **Vendor into your project**: run `tarmac python vendor .` next to your entry script (or `tarmac python vendor src/myapp` and import `from myapp.tarmac import job, resources, runtime`). Include `tarmac.py` in project sync. Upgrade unmodified copies with `tarmac python vendor --update <dir>`.
2. **One-off commands**: pass `--inject-python` on `tarmac run` (or `inject_python: true` in batch YAML) to inject the worker's bundled SDK for that job only.
3. **Offline behavior**: outside Tarmac (`TARMAC_REPORT_URL` unset), `job.enabled` and `runtime.enabled` are `False`, report calls and `flush()` return `False` without spawning threads, while `track()`, `log()`, `LogHandler`, and local `output()` / `artifact()` still work.

```python
import logging
from pathlib import Path
from tarmac import LogHandler, job, resources, runtime

logger = logging.getLogger("trainer")
logger.setLevel(logging.INFO)
logger.addHandler(LogHandler())

out_dir = job.output_dir if runtime.enabled else Path(".local/results")
resume = job.attempt > 1 and (out_dir / "checkpoints/latest.pt").exists()
job.config({"lr": 3e-4, "node": runtime.node_id, "gpus": runtime.gpus, "resume": resume})
job.message("Training started")

for epoch in range(1, 11):
    for phase, scale in (("train", 1.0), ("val", 1.2)):
        stage = f"Epoch {epoch}/10" if phase == "train" else "Validation"
        losses = [scale / epoch for _ in job.track(range(4), stage=stage)]
        job.metrics({"epoch": epoch, "loss": sum(losses) / len(losses)}, phase=phase)

job.artifact("score.txt").write_text("0.12\n", encoding="utf-8")
job.result({"best_epoch": 10}, conclusion="Validation loss reached 0.12.")
```

## SDK calls and resilience guarantees

- **`job.config(mapping)`**: replaces the run's configuration object (earlier objects remain in history). Automatically serializes `os.PathLike`, `Enum`, `set`, `Decimal`, and `numbers.Integral`/`Real`; exclude secrets and raw env dumps.
- **`job.track(iterable, *, stage, total=None, initial=0, min_interval=1.0)`** / **`job.progress(stage, current, total=None)`**: report completed counts for the **active loop**. Accepts Python `int` and `numbers.Integral` (e.g. `np.int64`). Keep `stage` fixed within a loop—changing `stage` or resetting a positive count to `0` starts a new stage visit and resets ETA/stall timing. Breaking out of `track()` does not mark completion.
- **`job.metrics(values, *, step=None, phase=None)`**: records numeric measurements grouped by `phase` (default `train`), independent of `stage`. **Non-finite floats (`NaN`/`Inf`) are skipped with a stderr warning** instead of raising, so transient gradient spikes never crash training.
- **`job.result(values=None, *, conclusion=None)`**: records `phase="summary"` final metrics, a written conclusion, or both. Non-finite metric keys are skipped safely; the process exit code determines job success.
- **`job.message(text)`**: records milestone text in the Messages timeline (keep per-item details in logs).
- **`job.output(relpath)`**: returns a resolved `Path` under `TARMAC_OUTPUT_DIR`, creating parent folders. Use for persistent checkpoints and large run outputs instead of hardcoding node paths in CLI flags.
- **`job.dep_output(name)`** / **`job.dep_names()`**: look up a succeeded upstream dependency's output directory on the same execution node (`TARMAC_DEPS`, raises `KeyError` if absent or on another node).
- **`job.artifact(relpath)`**: returns a resolved `Path` under `TARMAC_ARTIFACTS_DIR`, creating parent folders. Put large checkpoints in `job.output()` / `TARMAC_OUTPUT_DIR` instead.
- **`runtime`** (`from tarmac import runtime`): read `runtime.enabled`, `runtime.node_id`, `runtime.project`, `runtime.gpus`, and `runtime.tmp_dir` (auto-cleaned scratch dir on the node data disk).
- **`resources`** (`from tarmac import resources`): read `resources.path(name)` (or `resources[name]`), `resources.get(name, default=None)`, `resources.names()`, `resources.project_dir`, and `resources.shared_dir`.
- **`job.log(msg, fields=None, *, level="INFO", logger="job")`** & **`LogHandler()`** (`from tarmac import LogHandler`): emit structured JSON logs to stdout (`LogHandler` bridges Python's stdlib `logging`, forwarding optional `extra={"tarmac_fields": {...}}`).

## Coordinates and precision

Report from rank zero in distributed jobs. Fractional floats in `metrics`, `result`, and `step` are rounded to `TARMAC_REPORT_DIGITS` significant digits (default `6`, range `3–12`, `0` keeps original; configure via `tarmac settings --report-digits N`). Integer counters, `config`, and text are untouched.

| Pattern | Call |
| --- | --- |
| Once per epoch | `job.metrics({"epoch": epoch, "loss": loss})` |
| Per optimizer step | `job.metrics({"loss": loss}, step=global_step)` |
| Repeated validation within epoch | `job.metrics({"epoch": epoch, "loss": loss}, step=global_step, phase="val")` |
| Final evaluation / summary | `job.metrics({"acc": 0.91}, phase="test")` or `job.result({"acc": 0.91}, conclusion="...")` |

Use the same key across phases (`loss` with `phase="train"` and `phase="val"`) instead of duplicating phase prefixes like `train/loss`. Use integer `step` values for closely spaced points so rounded fractional coordinates do not merge.

## Delivery and querying

- **Non-blocking background queue**: `_Outbox` holds up to 64 reports per process on one daemon thread, coalescing adjacent intermediate progress updates while preserving stage transitions and measurements. If the queue is full, `put()` returns `False` immediately instead of stalling the training loop.
- **Transport**: reuses a persistent HTTP keep-alive connection (bypassing HTTP proxies) and automatically batches queued items into a JSON array when `TARMAC_REPORT_BATCH=1`.
- **Confirmation & fork safety**: call `job.flush(timeout=5)` before critical handoffs (returns `False` on timeout or any dropped/failed report since the last completed flush). `atexit` flushes up to 5s on normal exit; forked child processes reset their outbox automatically.
- **API queries**: `GET /api/jobs/{id}/metrics` accepts `?attempt=current|all|<N>` (1-based attempt number), `&after_id=N`, and `&include_messages=1` (includes standalone `config`, `message`, and `conclusion` entries).

## Structured logs & HTTP reporting for any language

Any language can write one JSON object per stdout line for structured log filtering:

```json
{"tarmac_log":1,"time":"2026-04-20T09:10:00Z","level":"WARNING","logger":"train","message":"retry","fields":{"attempt":2}}
```

Timestamped Loguru lines (`YYYY-MM-DD HH:MM:SS.SSS +08:00 | LEVEL | module:func:line - msg`) are also parsed for level/logger filtering.

For non-Python telemetry, POST a JSON object (or a JSON array of up to 256 objects, max 4 MiB body) to `"$TARMAC_REPORT_URL"` with `Content-Type: application/json`, bypassing proxies. Because the worker injects a unique `exec_id` and `token` into each job's `TARMAC_REPORT_URL`, reports from inside the process are automatically bound to the current attempt:

```bash
curl -fsS --max-time 3 --noproxy '*' "$TARMAC_REPORT_URL" -H 'Content-Type: application/json' \
  -d '{"stage":"Validation","current":7,"total":10,"phase":"val","metrics":{"epoch":7,"loss":0.62,"AP":0.83}}'
```
