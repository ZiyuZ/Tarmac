# Reporting from a job

[Documentation](README.md) · [Jobs and batches](jobs.md) · [简体中文](reporting.zh-CN.md)

Tarmac captures stdout and stderr automatically. To report progress and measurements from Python, run `tarmac python --help` for SDK signatures and examples.

## Add the SDK to a project

Run `tarmac python vendor <dir>` to generate `tarmac.py` in the source directory you choose. In an empty directory, run `tarmac python vendor .` and save this example as `train.py` next to the generated module.

```python
from tarmac import job

job.message("Training started")
for epoch in range(1, 11):
    for phase, scale in (("train", 1.0), ("val", 1.2)):
        stage = f"Epoch {epoch}/10" if phase == "train" else "Validation"
        losses = [scale / epoch for _ in job.track(range(4), stage=stage)]
        job.metrics({"epoch": epoch, "loss": sum(losses) / len(losses)}, phase=phase)

job.artifact("score.txt").write_text("0.12", encoding="utf-8")
job.result({"best_epoch": 10}, conclusion="Validation loss reached 0.12.")
```

This example uses Python 3.9+ and uv. Run the script directly, then submit the same command to the local worker. Outside a job, reporting is disabled and local logs and artifacts still work. For a remote worker, check Python and uv there and include both `tarmac.py` and `train.py` in the sync.

```sh
uv run python train.py
tarmac run --node local -- uv run python train.py
```

After the job finishes, use the returned ID to check delivery and retrieve the file.

```sh
tarmac result <job_id>
tarmac pull -o ./out <job_id>
```

Look for validation loss `0.12`, the conclusion and the file `out/score.txt`. Use `job.artifact()` for small files under `TARMAC_ARTIFACTS_DIR`. Write large files such as checkpoints via `job.output("checkpoint.pt")` (under `job.output_dir` / `TARMAC_OUTPUT_DIR`) and fetch them by path, for example `tarmac pull -o ./out <job_id> checkpoint.pt`.

Read [datasets and caches](resources.md) by name with `resources.path("imagenet")` (or `resources["imagenet"]`) from `from tarmac import resources`. It returns a `pathlib.Path` on the execution node. Read host execution context (`runtime.enabled`, `runtime.node_id`, `runtime.project`, `runtime.gpus`, `runtime.tmp_dir`) from `from tarmac import runtime`, and retry/attempt context (`job.attempt`, `job.execution_id`) from `job`.

Python reports use a non-blocking background queue with HTTP keep-alive and automatic batching. Non-finite floats (`NaN`/`Inf`) in `metrics()` or `result()` are skipped with a stderr warning so numerical spikes never crash training. Attach `LogHandler()` (`from tarmac import LogHandler`) to Python's `logging` module to emit structured logs automatically. Check `job.flush(timeout=5)` when delivery matters before exit. In distributed jobs, report from rank zero only.

For a package, place the file inside it with `tarmac python vendor src/myapp` and use `from myapp.tarmac import job, resources, runtime`. To refresh the SDK, `tarmac python vendor --update <dir>` only updates an unmodified generated file.

## Report the active stage

Use `job.track(files, stage="Export")` for a loop, or `job.progress(stage, current, total=None)` for manual updates. `current` counts completed units. Tarmac calculates the percentage when you supply `total`. Hover over or tap the percentage to see the counts. Omit an unknown total to show just the count.

A job can switch stages in the middle of a loop. For example, training can pause at 80% for validation and then resume at 80%.

```python
job.progress("Epoch 4/10", 80, 100)
job.progress("Validation", 0, 20)
job.progress("Validation", 20, 20)
job.progress("Epoch 4/10", 80, 100)
```

Each validation pass can reach 100% while the job is running. Check `jobs[0].status` in `tarmac status <job_id>` for the outcome.

Keep `stage` fixed within each loop. Tarmac displays the name as supplied. Changing it or resetting a positive count to zero restarts stage timing and ETA. For a checkpoint, pass only the remaining items to `job.track(remaining, stage="Export", initial=60, total=100)`.

## Record measurements and results

Metric series use `phase` (default `train`) independently of the displayed stage. For repeated validation, use `phase="val"` and distinct chart coordinates such as `step` or fractional `metrics["epoch"]`.

Only explicit messages such as `job.message("Training started")` appear in Messages. The epoch in `metrics` is a chart coordinate. `result` accepts final numbers, a written conclusion or both.

In **Settings → Data, Artifacts & Retention** (or via `tarmac settings --report-digits N`), choose the significant digits for new dispatches (default 6, range 3–12, or **Keep original** / `0`). The SDK and HTTP endpoint round fractional metrics, results and steps. For example, `1.23456789` becomes `1.23457`. Ranking and CSV use the saved values. Displayed decimal places in **Metrics & charts** only affect the dashboard.

## One-off commands

Workers leave `PYTHONPATH` unchanged by default. For a temporary command, explicitly enable the worker's SDK with `--inject-python`, or set `inject_python: true` on the job in a batch.

```sh
tarmac run --inject-python -- uv run python -c 'from tarmac import job; job.metrics({"loss": 0.24})'
```

## Other languages

POST a JSON object to the worker-provided `TARMAC_REPORT_URL` from inside the job. Each attempt receives its own URL containing its execution ID and token, so reports are automatically bound to the current attempt without passing a job ID in the payload. Send `stage` and `current` together. Tarmac calculates the percentage when `total` is known.

```sh
curl -fsS --noproxy '*' --max-time 3 "$TARMAC_REPORT_URL" \
  -H 'Content-Type: application/json' \
  -d '{"stage":"Validation","current":5,"total":10,"phase":"val","metrics":{"epoch":4.5,"loss":0.24}}'
```

See the [reporting contract](../skills/tarmac/references/reporting.md) for environment variables, structured logs and delivery guarantees.
