# Reporting from a job

[Jobs and batches](jobs.md) · [简体中文](reporting.zh-CN.md)

Tarmac captures stdout and stderr automatically. To plot a measurement, pass a dictionary of numbers to the Python SDK.

```python
import tarmac_job as job

job.metrics({"loss": 0.24})
```

Workers expose the bundled module on `PYTHONPATH`. Save the code as `train.py` and run `tarmac run -- uv run python train.py` on a worker with uv and Python 3.9+.

## Progress and results

The following example uses tarmac-job 0.3. If your worker still bundles 0.2, see the [migration guide](#migrating-to-tarmac-job-03).

For a loop, `track` updates the percentage. Use the same metric name across phases to compare training and validation. This example uses synthetic data.

```python
import tarmac_job as job

job.progress(message="Training")
for epoch in job.track(range(1, 11)):
    job.metrics({"epoch": epoch, "loss": 1 / epoch})
    job.metrics({"epoch": epoch, "loss": 1.2 / epoch}, phase="val")

job.result({"best_epoch": 10}, conclusion="Validation loss reached 0.12.")
```

For manual updates, `job.progress(step=3, total=10, message="Processing")` reports 30% and the current stage. Use `result` for final numbers, a written finding or both. The process exit code determines success.

## Local development

From a project next to the Tarmac checkout, run `uv run --with ../Tarmac/python python train.py`. Without a worker, reports stay disabled and local logging and artifact writes still work. A saved path dependency must exist on every machine that resolves it.

## Other languages

POST a JSON object to the worker-provided URL from inside the job.

```sh
curl -fsS --noproxy '*' --max-time 3 "$TARMAC_REPORT_URL" \
  -H 'Content-Type: application/json' \
  -d '{"phase":"val","percent":50,"metrics":{"epoch":5,"loss":0.24}}'
```

See the [reporting contract](../skills/tarmac/SKILL.md#5-in-job-environment--reporting-contract) for environment variables, structured logs and delivery guarantees.

## Migrating to tarmac-job 0.3

This is a breaking SDK change. Update scripts and workers together. The HTTP format is unchanged.

| Previous call | Replacement |
| --- | --- |
| `metrics(loss=x)` | `metrics({"loss": x})` |
| `message(text)` | `progress(message=text)` |
| `summary(score=x)` and `conclusion(text)` | `result({"score": x}, conclusion=text)` |
| `report(...)` | Use the operation above that matches the data, or `config(mapping)` for settings |
| `log("read", size=n)` | `log("read", {"size": n})` |
| `Reporter.from_env()` | Call module functions and check `job.flush(timeout=5)` for delivery. Use HTTP for synchronous requests. |
| `get_logger`, `LogFormatter` | Use `job.log("ready", logger="train")` or keep your existing stdout logger. |
| `save_text`, `save_json`, `save_artifact` | Write to the path returned by `artifact(name)` with pathlib, json or shutil |
