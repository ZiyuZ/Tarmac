<p align="center">
  <img src="docs/assets/logo.svg" alt="Tarmac" width="64" height="64" />
</p>

<h1 align="center">Tarmac</h1>

<p align="center">
  A lightweight, self-hosted GPU job queue and remote task runner.
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-zinc.svg" alt="MIT License" /></a>
  <img src="https://img.shields.io/badge/go-1.24+-00ADD8.svg" alt="Go" />
</p>

<p align="center">
  <strong>English</strong> · <a href="README.zh-CN.md">简体中文</a>
</p>

---

Tarmac lets you queue, dispatch, and monitor shell commands across local and remote Linux/WSL2 GPU machines from a single binary. It is designed for small-scale machine learning and scientific computing workflows where full cluster orchestrators like Slurm or Kubernetes are heavier than needed.

<p align="center">
  <img src="docs/assets/screenshot.webp" alt="Tarmac Web UI" width="100%" />
</p>

## Features

- **Single binary**: Ships the controller, worker, CLI, SQLite store, and web interface in one executable with no container or database setup required.
- **Managed SSH workers**: Configure remote Linux/WSL2 nodes in the web UI; Tarmac deploys the worker binary over SSH, maintains the tunnel, and keeps running jobs alive across disconnects.
- **Incremental workspace sync**: Automatically syncs modified workspace files before dispatching remote jobs while respecting `.gitignore` rules, eliminating manual code copying.
- **GPU-aware scheduling**: Tracks GPU utilization, VRAM, CPU, memory, and disk space per node, assigns GPUs via `CUDA_VISIBLE_DEVICES`, and avoids GPUs occupied by external processes.
- **Batches and dependencies**: Group jobs into batches, declare execution dependencies (`--after`), compare train/test metrics side by side, and export or resubmit batch manifests.
- **Logs, metrics, and artifacts**: Stream live logs, plot training curves, collect lightweight artifacts automatically, and pull remote output files on demand.
- **Notifications and automation**: Trigger command hooks or webhooks on failure or batch completion, and control everything via CLI (`--json`) or the bundled coding agent skill.

## Installation

Building from source requires Go 1.24+, Node.js, `pnpm`, and [`just`](https://github.com/casey/just):

```bash
git clone https://github.com/ZiyuZ/Tarmac.git
cd Tarmac
just build
```

This produces a standalone `./tarmac` binary.

## Quick Start

Start the controller and web UI:

```bash
./tarmac server --listen 127.0.0.1:7700
```

Open `http://127.0.0.1:7700` to manage nodes, monitor queues, and view metrics. A local worker is registered automatically on first launch; remote SSH nodes can be added and tested directly from the **Nodes** view.

### Common CLI Commands

```bash
# Check node and queue status
tarmac status --json

# Submit a GPU job to a batch
tarmac run --batch exp-v1 --name train-s42 --node gpu-01 --gpus 1 -- \
  uv run python train.py --seed 42

# Append a dependent CPU evaluation job
tarmac run --batch exp-v1 --name eval-s42 --after <train_job_id> --gpus 0 -- \
  uv run python eval.py

# Submit or export a batch manifest
tarmac submit batch.yaml
tarmac export exp-v1 --format yaml

# Follow logs, inspect job details, and pull artifacts
tarmac logs <job_id> -f
tarmac show <job_id> --json
tarmac pull <job_id> -o ./artifacts

# Queue and node controls
tarmac cancel <job_id>
tarmac retry <job_id>
tarmac archive <batch_id>
tarmac node pause gpu-01
tarmac node resume gpu-01
```

## Reporting Progress and Metrics

Each job receives `TARMAC_OUTPUT_DIR`, `TARMAC_ARTIFACTS_DIR`, and `TARMAC_REPORT_URL` in its environment. Scripts can post progress and metrics using standard HTTP requests with no external SDK:

```python
import json
import os
import urllib.request

def report_progress(
    metrics: dict[str, float] | None = None,
    *,
    step: float | None = None,
    percent: float | None = None,
    message: str = "",
    phase: str = "train",
) -> None:
    url = os.environ.get("TARMAC_REPORT_URL")
    if not url:
        return
    payload: dict[str, object] = {
        "phase": phase,
        "message": message,
        "metrics": metrics or {},
    }
    if step is not None:
        payload["step"] = step
    if percent is not None:
        payload["percent"] = percent
    req = urllib.request.Request(
        url,
        data=json.dumps(payload).encode(),
        headers={"Content-Type": "application/json"},
    )
    try:
        urllib.request.urlopen(req, timeout=2)
    except Exception:
        pass

# Training step metrics (plotted as curves)
# report_progress({"train_loss": 0.12, "val_mAP": 0.78}, step=epoch, percent=epoch * 100 / total)
#
# Final evaluation metrics (shown in summary and batch comparison)
# report_progress({"test_mAP": 0.874, "test_loss": 0.19}, phase="test")
```

## Documentation

- [Design & Architecture](docs/README.md)
- [Coding Agent Skill](skills/tarmac/SKILL.md)

## Acknowledgements

Built with [Go](https://go.dev/), [modernc.org/sqlite](https://gitlab.com/cznic/sqlite), [React](https://react.dev/), [Tailwind CSS](https://tailwindcss.com/), [Radix UI](https://www.radix-ui.com/), [Observable Plot](https://observablehq.com/plot/), and [Lucide](https://lucide.dev/).

## License

[MIT](LICENSE)
