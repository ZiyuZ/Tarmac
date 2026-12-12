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

Under **Settings → Scheduling & Execution → External GPU Busy Threshold**, choose a percentage or a fixed MiB limit. By default, a 24 GiB GPU remains eligible at 12 GiB used and is skipped above that point. Raise the percentage to 70% to allow more shared usage, or set the fixed MiB limit to 0 to disable this check.

The controller uses total reported usage on each unassigned GPU as a proxy for external usage. If capacity is unknown, it uses the fixed limit (initially 1024 MiB). Updates apply to subsequent dispatches, including queued jobs. Assigned or reserved GPUs remain unavailable and jobs still require `min_vram_mb` free. The legacy default of 1024 MiB migrates to 50% unless fixed mode was explicitly saved. The **Nodes** page shows the global threshold and links to the setting.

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

Updated workers append the directory containing the bundled `tarmac_job` module to `PYTHONPATH`. Python 3.9+ scripts can use `import tarmac_job as job` without adding an SDK dependency. If the worker has [uv](https://docs.astral.sh/uv/), submit from the training project root.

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

If the project needs an explicit dependency across machines and every node can access the repository, use `uv add "git+https://github.com/ZiyuZ/Tarmac.git#subdirectory=python"` and sync `uv.lock`. For older workers without repository access, export the module next to the script using an updated CLI and include it in the sync.

```bash
test -e tarmac_job.py || tarmac python > tarmac_job.py
```

### Reporting example

Use `message` for stage changes and `metrics` for training measurements. A percentage sent with `job.progress(45)` only updates job progress. Final values from `summary` or `phase="test"` appear in Test Summary and Batch Comparison.

```python
import tarmac_job as job

epoch = 7
job.progress(step=epoch, total=100)                    # 7% progress bar
job.metrics(step=epoch, loss=0.62, lr=1e-7)            # phase="train" by default
job.message("evaluating")                              # stage transition
job.metrics({"test/AP": 0.87}, phase="test")           # Test Summary & Batch Compare
job.summary({"test/AP": 0.87, "test/loss": 0.19})      # final summary values

path = job.artifact("predictions.json")                # inside $TARMAC_ARTIFACTS_DIR
path.write_text('{"ok": true}')

print("plain stdout/stderr is streamed to the Logs tab")
job.log("training", level="INFO", epoch=epoch, loss=0.62)
job.get_logger("train").warning("high learning rate")
```

The training table and curves use the same `step`, labeled **Epoch** by default. If you report per training step, select **Step** in **Settings → Appearance & Language**. You can also choose 1–6 decimal places (default 4). Integers display without decimals. These settings leave the raw values unchanged.

Use names such as `train/loss` and `val/AP` to group metrics by prefix. Reports for the same phase and step share a row, with the latest value for each key. Auto layout splits more than five curves or widely different scales into panels. Hover to inspect the same step across panels. In overlay mode, hover over a legend item to preview one series or click to select several. Table header arrows indicate whether lower or higher values win.

Select the activity indicator in the queue to inspect the worker heartbeat, log writes, reports and CPU activity. Updated Linux and WSL workers sample process groups every two seconds. After two quiet minutes the UI shows a reminder. The job may still be waiting for data. GPU load includes other processes on the same device.

After a retry, the dashboard shows only the current attempt's metrics. `GET /api/jobs/{id}/metrics` includes earlier attempts. Append `?attempt=current` for the current attempt only.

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
  -d '{"step": 10, "percent": 50, "phase": "train", "metrics": {"train_loss": 0.12, "val_mAP": 0.78}}'

# Report final test metrics (shown in Test Summary & Batch Comparison)
curl -sf -X POST "$TARMAC_REPORT_URL" \
  -H "Content-Type: application/json" \
  -d '{"phase": "test", "metrics": {"test_mAP": 0.874, "test_loss": 0.19}}'
```

Agent completion notifications (Paseo) use the notifier flow in [skills/tarmac/SKILL.md](skills/tarmac/SKILL.md).

## Documentation

- [Design & Architecture](docs/README.md)
- [Coding Agent Skill](skills/tarmac/SKILL.md)

## Acknowledgements

Built with [Go](https://go.dev/), [modernc.org/sqlite](https://gitlab.com/cznic/sqlite), [React](https://react.dev/), [Tailwind CSS](https://tailwindcss.com/), [Radix UI](https://www.radix-ui.com/), [Observable Plot](https://observablehq.com/plot/), and [Lucide](https://lucide.dev/).

## License

[MIT](LICENSE)
