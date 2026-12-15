# Reporting from a job

[Documentation](README.md) · [Jobs and batches](jobs.md) · [简体中文](reporting.zh-CN.md)

Tarmac captures stdout and stderr automatically. To report progress and measurements from Python, run `tarmac python --help` for SDK signatures and examples.

## Add the SDK to a project

Run `tarmac python vendor <dir>` to generate `tarmac.py` in the source directory you choose. In an empty directory, run `tarmac python vendor .` and save this example as `train.py` next to the generated module.

```python
import tarmac as job

job.message("Training started")
for epoch in job.track(range(1, 11), unit="Epoch"):
    job.metrics({"epoch": epoch, "loss": 1 / epoch})
    job.metrics({"epoch": epoch, "loss": 1.2 / epoch}, phase="val")

job.artifact("score.txt").write_text("0.12", encoding="utf-8")
job.result({"best_epoch": 10}, conclusion="Validation loss reached 0.12.")
```

The queue and job details share one progress label and percentage. For example, `track` can report `Epoch 3/10` and 30%. For manual updates, use `job.progress(30, label="Processing")`. You can also update either field alone and keep the other unchanged.

Only explicit messages such as `job.message("Training started")` appear in Messages. The epoch in `metrics` is a chart coordinate. `result` accepts final numbers, a written conclusion or both.

In **Settings → Metrics & charts**, choose the significant digits for new dispatches (default 6, range 3–12, or **Keep original**). The SDK and HTTP endpoint round fractional metrics, results, steps and percentages. For example, `1.23456789` becomes `1.23457`. Ranking and CSV use the saved values. Displayed decimal places only affect the dashboard.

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

Read [datasets and caches](resources.md) by name with `job.resource("imagenet")`. It returns a `pathlib.Path` on the execution node.

Python reports use a background queue. Check the return value of `job.flush(timeout=5)` when delivery matters before exit. In distributed jobs, report from rank zero only.

For a package, place the file inside it with `tarmac python vendor src/myapp` and use `from myapp import tarmac as job`. To refresh the SDK, `tarmac python vendor --update <dir>` only updates an unmodified generated file.

## One-off commands

Workers leave `PYTHONPATH` unchanged by default. For a temporary command, explicitly enable the worker's SDK with `--inject-python`, or set `inject_python: true` on the job in a batch.

```sh
tarmac run --inject-python -- uv run python -c 'import tarmac as job; job.metrics({"loss": 0.24})'
```

## Other languages

POST a JSON object to the worker-provided URL from inside the job. Use `label` for the current progress label and `message` for an entry in Messages.

```sh
curl -fsS --noproxy '*' --max-time 3 "$TARMAC_REPORT_URL" \
  -H 'Content-Type: application/json' \
  -d '{"phase":"val","label":"Validating","percent":50,"metrics":{"epoch":5,"loss":0.24}}'
```

See the [reporting contract](../skills/tarmac/references/reporting.md) for environment variables, structured logs and delivery guarantees.
