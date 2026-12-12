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
  <img src="docs/assets/screenshot.webp" alt="Tarmac Web UI" width="100%" />
</p>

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

### GPU scheduling

Set the external GPU memory threshold under **Settings → Scheduling & Execution**. It defaults to 50%. A 24 GiB card is eligible at 12 GiB used and skipped above that. When enabled, the check waits for a valid capacity sample for each card. Set 0 to disable it. Use `--min-vram 16384` to require at least 16 GiB free per card for a job.

The worker samples GPUs in the background. If a probe fails or exceeds five seconds, the worker keeps serving the last snapshot with `gpu_sampled_at` and `gpu_probe_error`. The controller pauses new GPU assignments to that node until a successful sample. CPU tasks and running jobs can continue. Use `tarmac show -t <job-id>` to check why a job is queued.

### Version and batch management

Run `tarmac version` for the local CLI version. The sidebar and **Controller Status** panel show the connected controller version from `GET /api/version`.

**Archive all completed** applies to all active batches, including those hidden by filters. Confirm the count in the UI, or use `tarmac archive --completed` for immediate execution. Only nonempty batches whose jobs have all succeeded, failed, been cancelled or been blocked qualify. Restore an individual batch with `tarmac unarchive <batch_id>`.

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

Use `message` for stage changes. When reporting once per epoch, just pass `epoch`. Training and validation can use the same metric names and are compared separately.

```python
import tarmac_job as job

epoch, total_epochs = 7, 10
job.progress(100 * epoch / total_epochs)
job.metrics(epoch=epoch, loss=0.62, lr=1e-7)
job.metrics(epoch=epoch, phase="val", loss=0.7, AP=0.83)
job.message("evaluating")
job.metrics(phase="test", AP=0.87)
job.summary(best_epoch=epoch)

path = job.artifact("predictions.json")                # inside $TARMAC_ARTIFACTS_DIR
path.write_text('{"ok": true}')
```

For updates within an epoch use `job.metrics(step=global_step, loss=loss)`. The UI chooses the axis automatically. Star metrics per project, choose a primary metric, and pin an observation across linked charts. The table highlights column extrema and the primary metric’s best row. Integers stay whole. Decimal precision is adjustable from 1–6 places and defaults to 4.

The queue shows heartbeats, log activity and elapsed time since actual progress separately. Repeated reports at the same progress do not reset the timer. A warning never cancels a job.

After a retry, the Metrics tab shows the current attempt and offers a JSON download of all attempts. `GET /api/jobs/{id}/metrics` defaults to the current attempt. Append `?attempt=all` for the full history.

Reporting calls are no-ops when `TARMAC_REPORT_URL` is unset, so the same script runs locally unchanged (`job.artifact()` still works and writes into the local artifacts directory). Use `job.Reporter.from_env(strict=True)` when you instead want missing configuration or delivery failures to raise:

```python
reporter = job.Reporter.from_env(strict=True)
reporter.progress(50)
```

`curl` works too:

```bash
# Report a training step
curl -sf -X POST "$TARMAC_REPORT_URL" \
  -H "Content-Type: application/json" \
  -d '{"step": 10, "percent": 50, "phase": "train", "metrics": {"loss": 0.12}}'

# Report final test metrics (shown in Test Summary & Batch Comparison)
curl -sf -X POST "$TARMAC_REPORT_URL" \
  -H "Content-Type: application/json" \
  -d '{"phase": "test", "metrics": {"mAP": 0.874, "loss": 0.19}}'
```

To notify a Paseo session on completion, [register a shared channel once](skills/tarmac/SKILL.md#notify-the-requesting-agent-on-completion). The submitting agent can then add `--notify "paseo:${PASEO_AGENT_ID:?}" --notify-on batch_only` to `tarmac run`. Use a separate batch for each receiver.

### Structured logs

Plain stdout/stderr still streams to the Logs tab. Structured logs add color-coded levels, filters by level and source, field search and a raw JSON view. Logs go directly to stdout without an HTTP request.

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
