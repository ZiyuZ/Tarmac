# Reporting from a job

[Documentation](README.md) · [Jobs and batches](jobs.md) · [简体中文](reporting.zh-CN.md)

Tarmac captures stdout and stderr automatically. To report progress and measurements from Python, run `tarmac python --help` for SDK signatures and examples.

## Add the SDK to a project

Run `tarmac python vendor <dir>` to generate `tarmac.py` in the source directory you choose. In an empty directory, run `tarmac python vendor .` and save this example as `train.py` next to the generated module.

```python
import tarmac as job

job.progress(message="Training")
for epoch in job.track(range(1, 11)):
    job.metrics({"epoch": epoch, "loss": 1 / epoch})
    job.metrics({"epoch": epoch, "loss": 1.2 / epoch}, phase="val")

job.artifact("score.txt").write_text("0.12", encoding="utf-8")
job.result({"best_epoch": 10}, conclusion="Validation loss reached 0.12.")
```

`track` reports the percentage as the loop runs. To report manually, `job.progress(step=3, total=10, message="Processing")` sends 30% and the current stage. `result` accepts final numbers, a written conclusion or both.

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

Look for validation loss `0.12`, the conclusion and the file `out/score.txt`. Use `job.artifact()` for small files under `TARMAC_ARTIFACTS_DIR`. Write large files to `TARMAC_OUTPUT_DIR` and fetch them by path, for example `tarmac pull -o ./out <job_id> checkpoint.pt`.

Python reports use a background queue. Check the return value of `job.flush(timeout=5)` when delivery matters before exit. In distributed jobs, report from rank zero only.

For a package, place the file inside it with `tarmac python vendor src/myapp` and use `from myapp import tarmac as job`. To refresh the SDK, `tarmac python vendor --update <dir>` only updates an unmodified generated file.

## One-off commands

Workers leave `PYTHONPATH` unchanged by default. For a temporary command, explicitly enable the worker's SDK with `--inject-python`, or set `inject_python: true` on the job in a batch.

```sh
tarmac run --inject-python -- uv run python -c 'import tarmac as job; job.metrics({"loss": 0.24})'
```

## Other languages

POST a JSON object to the worker-provided URL from inside the job.

```sh
curl -fsS --noproxy '*' --max-time 3 "$TARMAC_REPORT_URL" \
  -H 'Content-Type: application/json' \
  -d '{"phase":"val","percent":50,"metrics":{"epoch":5,"loss":0.24}}'
```

See the [reporting contract](../skills/tarmac/references/reporting.md) for environment variables, structured logs and delivery guarantees.
