<p align="center">
  <img src="docs/assets/logo.svg" alt="Tarmac" width="64" height="64" />
</p>

<h1 align="center">Tarmac</h1>

<p align="center">
  A lightweight, self-hosted job queue and remote task runner built for coding agents and developers.
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-18181b?style=flat-square" alt="MIT License" /></a>
  <img src="https://img.shields.io/badge/go-1.24+-00ADD8?style=flat-square" alt="Go" />
  <img src="https://img.shields.io/badge/agent--first-CLI%20%2B%20Skill-2563eb?style=flat-square" alt="Agent-First" />
</p>

<p align="center">
  <strong>English</strong> · <a href="README.zh-CN.md">简体中文</a>
</p>

---

Tarmac queues, dispatches, and monitors shell commands across local and remote Linux/WSL2 machines from a single binary. It is built for workflows where coding agents or developers iterate on code locally and offload builds, evaluations, batch pipelines, or GPU workloads to remote hosts without the overhead of Slurm or Kubernetes.

<p align="center">
  <img src="docs/assets/screenshot.webp" alt="Tarmac dashboard showing the job queue, training progress and structured logs in dark mode" width="100%" />
</p>

Choose Default, Tokyo or One in **Settings → Appearance & Language**. Switching between light and dark keeps the selected family. [Compare the three pairs](docs/assets/palettes.webp).

## Agent-First Workflow

Tarmac is designed to be operated directly by coding agents (Codex, Claude Code, Paseo, Antigravity, etc.) as easily as by humans:

- **JSON-first CLI**: Query and control commands output clean JSON by default so agents never have to remember flags; pass `-t` / `--text` for human-readable output.
- **Bundled Agent Skill**: Embedded directly in the binary — run `tarmac skill` to print the full operator guide or `tarmac skill install` to install [skills/tarmac/SKILL.md](skills/tarmac/SKILL.md) into `~/.agents/skills/tarmac/`.
- **Coalesced Callback Hooks**: Configure local command hooks or webhooks to notify an active agent session when a batch finishes or fails, with debounce merging to avoid alert floods.

## Features

- **Single binary**: Ships the controller, worker, CLI, SQLite store, and web interface in one executable with no container or database setup required.
- **SSH & direct workers**: Deploy workers over SSH with automatic tunneling, or run a standalone `tarmac worker` daemon with password-based token enrollment (no SSH keys required) and per-client workspace isolation.
- **Incremental workspace sync**: Automatically syncs modified workspace files before dispatching remote jobs while respecting `.gitignore` rules, eliminating manual code copying.
- **Host & optional GPU telemetry**: Tracks CPU, memory, disk space, and (when present) GPU utilization and VRAM per node, assigning GPUs via `CUDA_VISIBLE_DEVICES` and avoiding GPUs occupied by external processes.
- **Batches and dependencies**: Group jobs into batches, declare execution dependencies (`--after`), compare train and test metrics side by side, and export or resubmit batch manifests.
- **Logs, metrics, and artifacts**: Stream live logs, plot training curves, collect lightweight artifacts automatically, and pull remote output files on demand.

## Installation

### Prebuilt Binary

**Linux / WSL2** (installs to `~/.local/bin/tarmac`):

```bash
curl -fsSL https://raw.githubusercontent.com/ZiyuZ/Tarmac/main/install.sh | sh
```

**Windows** (PowerShell, installs to `%USERPROFILE%\.local\bin\tarmac.exe`):

```powershell
irm https://raw.githubusercontent.com/ZiyuZ/Tarmac/main/install.ps1 | iex
```

**Upgrading**: Once installed, update in place with SHA-256 verification on Linux, WSL2, or Windows:

```bash
tarmac update          # Download and replace with the latest release
tarmac update --check  # Check for updates without installing
```

Upgrade idle controllers and workers together. Back up the database before the [v0.3.0 schema upgrade](docs/releases/v0.3.0.md#upgrade-notes). Reconnect managed SSH nodes after restarting the controller.

### Build from Source

Requires Go 1.24+, Node.js, `pnpm`, and [`just`](https://github.com/casey/just):

```bash
git clone https://github.com/ZiyuZ/Tarmac.git
cd Tarmac
just build
```

This produces a standalone `./tarmac` binary.

## Quick Start

Start the controller and web UI (or install it as a background daemon with `tarmac service install server`):

```bash
./tarmac server --listen 127.0.0.1:7700
```

To share a remote machine without exposing SSH, run a standalone worker daemon with a password:

```bash
tarmac service install worker --listen 0.0.0.0:7701 --password <secret>
```

Open `http://127.0.0.1:7700` to manage nodes, monitor queues, and view metrics. A local worker is registered automatically on first launch; SSH and direct worker nodes can be added and tested directly from the **Nodes** view.

Open the dashboard over HTTPS or a loopback address. Use your browser’s install menu or choose **Install Tarmac** in the command palette when the browser offers installation. Live data requires a controller connection.

The controller saves appearance, language, chart preferences, table orientation, sorting and saved filters in SQLite. All devices on this controller share those choices. The sidebar width is device-specific. Notification history supports archiving and restoring individual receipts or the currently loaded rows. Archived receipts still count for delivery deduplication.

Before upgrading, let active jobs finish and back up the database. The controller migrates to schema version 3 on first start. Use the same release on the controller and workers.

### GPU scheduling

Set the external GPU memory threshold under **Settings → Scheduling & Execution**. It defaults to 50%. A 24 GiB card is eligible at 12 GiB used and skipped above that. When enabled, the check waits for a valid capacity sample for each card. Set 0 to disable it. Use `--min-vram 16384` to require at least 16 GiB free per card for a job.

The worker samples GPUs in the background. If a probe fails or exceeds five seconds, the worker keeps serving the last snapshot with `gpu_sampled_at` and `gpu_probe_error`. The controller pauses new GPU assignments to that node until a successful sample. CPU tasks and running jobs can continue. Use `tarmac show -t <job-id>` to check why a job is queued.

### Version and batch management

Run `tarmac version` for the local CLI version. The sidebar and **Controller Status** panel show the connected controller version from `GET /api/version`.

**Archive all completed** applies to all active batches, including those hidden by filters. Confirm the count in the UI, or use `tarmac archive --completed` for immediate execution. Only nonempty batches whose jobs have all succeeded, failed, been cancelled or been blocked qualify. Restore an individual batch with `tarmac unarchive <batch_id>`.

For automatic cleanup, go to **Settings → Scheduling & Execution → Auto-archive batches**. Choose 24 hours, 3 days or 7 days after the last job finishes. The default is off. Enabling it also archives older eligible batches. Restoring a batch restarts the timer. Appending a job or retrying one brings the batch back to the active list. Archiving leaves logs and artifacts in place.

On combined charts, hover over a legend label to preview a line. Click or tap to lock the focus and tap again to reset. The axes stay fixed. Use the picker to change which jobs or metrics appear.

### CLI Examples

```bash
# Check node and queue status (JSON by default; pass -t/--text for human-readable output)
tarmac status
tarmac status -t

# Submit a job to a batch (any shell command works; add -g N if GPU slots are needed)
tarmac run -b exp-v1 -n run-a --node worker-01 -- \
  ./scripts/run.sh --seed 42

# Append a dependent job (e.g. evaluation, build, or post-processing)
tarmac run -b exp-v1 -n verify-a --after <upstream_job_id> -- \
  ./scripts/verify.sh --seed 42

# Submit or export a batch manifest
tarmac submit batch.yaml
tarmac export -f yaml exp-v1

# Follow logs, inspect job details, and pull artifacts
tarmac logs -f <job_id>
tarmac logs --list-attempts <job_id>
tarmac logs --attempt 1 --tail 40 <job_id>
tarmac show <job_id>
tarmac pull -o ./artifacts <job_id>

# Print or install the bundled Agent Skill
tarmac skill
tarmac skill install

# Queue, node, and service controls
tarmac cancel <job_id>
tarmac retry <job_id>
tarmac reorder --front <job_id>
tarmac archive <batch_id>
tarmac node pause worker-01
tarmac node resume worker-01
tarmac service status
```

### Agent callbacks and results

[Register a shared channel once](skills/tarmac/SKILL.md#notify-the-requesting-agent-on-completion). Use `--notify-self` on `run` or `submit` for one callback per batch by default. It reads `TARMAC_NOTIFY_REF=name:target` first, then `PASEO_AGENT_ID`. Alternatively, specify `--notify name:target --notify-on batch_only`. Other clients such as Codex need a channel that can reach the receiving thread. Use a separate batch for each receiver.

```bash
tarmac submit --notify-self batch.yaml
tarmac result <job_id>
tarmac result <batch_id>
tarmac compare --objective val/loss --goal min <batch_id>
tarmac compare --baseline <job_a> <job_a> <job_b>
tarmac diagnose <job_id>
tarmac logs --level ERROR --tail 20 <job_id>
```

Results cover the current attempt's config, conclusion, artifacts, duration and measurements per phase. Retries share the output directory, so check artifact provenance. Comparisons include configuration changes and baseline deltas. Only successful runs are ranked. Use `--objective` to inspect metrics from the same best observation. Control and queries are available via CLI or HTTP. See the [Skill](skills/tarmac/SKILL.md#read-and-compare-results).

### Batch YAML Format

Use `tarmac submit batch.yaml` (or pipe via `tarmac submit -`) to submit multiple dependent jobs at once:

```yaml
batch_id: exp-v1
project_dir: /path/to/project
jobs:
  - name: step-1
    command: ["./scripts/run.sh", "--seed", "42"]
    node: worker-01           # node ID or "auto"
    gpus: 0                   # optional: >0 to request GPU slots
  - name: step-2
    command: ["./scripts/eval.sh", "--seed", "42"]
    node: auto
    gpus: 0
    depends_on: ["step-1"]    # references a job name in this batch or an existing job ID
```

## Reporting Progress and Metrics

### Run a job with uv on a worker

Workers append the directory containing the bundled `tarmac_job` module to `PYTHONPATH`. Python 3.9+ scripts can use `import tarmac_job as job` without adding an SDK dependency. If the worker has [uv](https://docs.astral.sh/uv/), submit from the training project root.

```bash
tarmac run -n train -- uv run python train.py
```

For one GPU, add `-g 1` before `--`. The SDK uses only the standard library. It reads the job identifiers (`TARMAC_JOB_ID`, `TARMAC_JOB_NAME`, `TARMAC_BATCH_ID`), paths (`TARMAC_OUTPUT_DIR`, `TARMAC_ARTIFACTS_DIR`) and reporting endpoint (`TARMAC_REPORT_URL`) from the environment set by the worker.

### Use the SDK locally with uv

uv can install `tarmac-job` directly from the [`python/`](python/) directory in a Tarmac checkout. No manual wheel build or PyPI release is needed. Run these commands from a training project next to the `Tarmac/` checkout.

```bash
# Use the SDK for this invocation only
uv run --with ../Tarmac/python python train.py

# For repeated use, add a directory dependency to an existing uv project
uv add ../Tarmac/python
uv run python train.py
```

For SDK development, use `uv add --editable ../Tarmac/python` when adding the dependency. Run `just sdk-test` from the Tarmac repository root to test the directory install.

**Check paths before remote runs.** `uv add` records a local path in the project configuration. Tarmac normally syncs only the job's working directory. If the worker lacks `../Tarmac/python`, uv can fail before the script starts. Prefer the bundled module on workers and `uv run --with` for local testing.

If the project needs an explicit dependency across machines and every node can access the repository, use `uv add "git+https://github.com/ZiyuZ/Tarmac.git#subdirectory=python"` and sync `uv.lock`. For offline development you can also export a standalone copy.

```bash
test -e tarmac_job.py || tarmac python > tarmac_job.py
```

### Reporting example

This runnable example uses synthetic measurements. Substitute your own values and keep the same metric names for training and validation.

```python
import tarmac_job as job

epochs = 10
job.config({"epochs": epochs, "optimizer": {"name": "AdamW", "lr": 1e-4}})
job.message("training")
for epoch in job.track(range(1, epochs + 1)):
    job.metrics(epoch=epoch, loss=1 / epoch)
    job.metrics(epoch=epoch, phase="val", loss=1.2 / epoch)
job.message("evaluating")
job.metrics(phase="test", AP=0.87)
job.summary(best_epoch=10)
job.conclusion("Validation loss reached 0.12 at epoch 10.")
job.save_json("results/score.json", {"AP": 0.87})
if job.enabled and not job.flush(timeout=5):
    job.log("Could not confirm delivery of all reports", level="WARNING")
```

- `job.config(mapping)` accepts any JSON object with project-defined fields. Each report replaces the current configuration in full. Earlier values can remain in history, so exclude credentials, tokens and environment dumps. `job.conclusion(text)` records a written finding. The last conclusion for the execution wins.
- `job.track(items)` reports percent after each loop body completes, using `len(items)` or an explicit `total`. A break or exception skips the final 100%. Set `unit="epoch"` or `unit="step"` to also count completed items from one. `min_interval` defaults to one second. Use `job.progress(45)` for manual progress.
- `job.save_json(name, value)`, `job.save_text(name, text)` and `job.save_artifact(source, name=None)` write JSON, write text or copy a file into the artifacts directory and return its `Path`. For custom file formats, `job.artifact(name)` creates parent folders and returns the destination path.

The job chooses one progress unit. Use `job.progress(epoch=3, total=10)` for training passes, `job.progress(step=3, total=10)` for optimizer updates or general work units, or `job.progress(30)` for percentage alone.

The UI chooses the axis automatically. Star metrics per project, choose a primary metric, and pin an observation across linked charts. Use **Transpose table** beside **Primary metric** to put metrics down the left and observations across the top. Both orientations highlight individual extrema and the primary metric’s best observation. Integers stay whole. Decimal precision is adjustable from 1–6 places and defaults to 4.

The queue shows heartbeats, log activity and elapsed time since actual progress separately. Repeated reports at the same progress do not reset the timer. A warning never cancels a job.

After a retry, the Results tab shows the current attempt and offers a JSON download of all attempts. `GET /api/jobs/{id}/metrics` defaults to the current attempt. Use `?attempt=all&include_messages=1` for the full history including configurations and conclusions.

### Confirm delivery

Module-level reports use one background thread and a bounded queue. `True` means queued. Adjacent progress updates of the same kind can coalesce. Metrics and final results are sent individually. `job.flush(timeout=5)` waits for delivery and returns `False` on timeout or failure. Normal exit waits up to five seconds automatically. Without `TARMAC_REPORT_URL`, reporting and `flush` return `False`. Iteration, logs and local artifacts still work.

For synchronous confirmation, use `reporter = job.Reporter.from_env()`. Then `reporter.progress(50)` returns `True` when the worker accepts the report. Use `job.Reporter.from_env(strict=True)` to raise on a missing URL or failed delivery.

### Report over HTTP from any language

POST a single JSON object to `$TARMAC_REPORT_URL`. Combine fields as needed. Put `epoch` inside `metrics` and keep `step` and `percent` at the top level.

```bash
curl -fsS --max-time 3 --noproxy '*' "$TARMAC_REPORT_URL" -H 'Content-Type: application/json' \
  -d '{"config":{"epochs":10,"lr":0.0001},"message":"training"}'
curl -fsS --max-time 3 --noproxy '*' "$TARMAC_REPORT_URL" -H 'Content-Type: application/json' \
  -d '{"step":10,"percent":50,"phase":"train","metrics":{"epoch":5,"loss":0.2}}'
curl -fsS --max-time 3 --noproxy '*' "$TARMAC_REPORT_URL" -H 'Content-Type: application/json' \
  -d '{"phase":"test","metrics":{"AP":0.87},"conclusion":"Held-out AP reached 0.87."}'
```

### Structured logs

After a retry, use the selector on the Logs tab to inspect a previous exit code, failure reason and log. Older archives may contain only the log. Hover or tap a record’s time or module for the full timestamp and source. The viewer highlights assignments, numbers and literals in plain and structured messages. **Raw** shows the original text and blank lines.

The Logs tab wraps each stdout or stderr record to the panel width. Tagged JSON and timestamped Loguru lines with a call site show the level and source separately. Search, filter by level or logger, or switch to the original text. SDK fields appear alongside the message. Logging goes to stdout without an HTTP request.

```python
import tarmac_job as job

job.log("epoch finished", epoch=7, loss=0.62)
job.get_logger("train").warning("retry", extra={"fields": {"attempt": 2}})
```

For an existing Python console handler, use `handler.setFormatter(job.LogFormatter())`. Any language can emit the same JSON to stdout, one object per line.

```json
{"tarmac_log":1,"time":"2026-04-20T09:10:00Z","level":"WARNING","logger":"train","message":"retry","fields":{"attempt":2}}
```

Set `tarmac_log` to the number `1` and `time` to an RFC 3339 string with a time zone. Supply strings for `level`, `logger` and `message`. The `fields` object is optional. Use a JSON library to escape special characters and newlines.

## Documentation

- [Design & Architecture](docs/README.md)
- [Coding Agent Skill](skills/tarmac/SKILL.md)

## Acknowledgements

Built with [Go](https://go.dev/), [modernc.org/sqlite](https://gitlab.com/cznic/sqlite), [React](https://react.dev/), [Tailwind CSS](https://tailwindcss.com/), [Radix UI](https://www.radix-ui.com/), [Observable Plot](https://observablehq.com/plot/), and [Lucide](https://lucide.dev/).

## License

[MIT](LICENSE)
