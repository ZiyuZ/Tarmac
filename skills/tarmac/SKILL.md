---
name: tarmac
description: Operate Tarmac to submit single jobs or dependent batches, inspect GPU nodes and queues, stream logs, compare train/test metrics, fetch artifacts, and configure notifications.
---

# Tarmac Operator Skill

Use this skill when running experiments, training/evaluation scripts, or batch pipelines across local or remote SSH GPU nodes managed by **Tarmac**.

## Connection

By default, `tarmac` talks to `http://127.0.0.1:7700`. Override with `--server <url>` (accepted before or after any subcommand) or `TARMAC_SERVER`.
Always prefer `--json` on read/submit commands when parsing output programmatically.

## Core Workflow

### 1. Inspect Nodes & Queue First
Before choosing a node or submitting GPU jobs, check which nodes are online, paused, or have GPUs occupied by external processes:

```bash
tarmac status --json
tarmac node list --json
```

### 2. Submit Jobs & Dependent Batches
Every job belongs to a **batch** (omitting `--batch` creates a single-task batch). You can append new jobs to an existing batch at any time.

```bash
# Single GPU job on a specific node
tarmac run --batch exp-v1 --name train-s42 --node gpu-01 --gpus 1 --json -- \
  uv run python train.py --seed 42

# CPU-only evaluation job depending on the training job
tarmac run --batch exp-v1 --name eval-s42 --after <train_job_id> --gpus 0 --json -- \
  uv run python eval.py

# Submit a multi-job batch with dependencies from JSON or YAML (file or stdin)
tarmac submit batch.yaml --json

# Export an existing batch back to YAML/JSON for reproducibility
tarmac export exp-v1 --format yaml
```

Example `batch.yaml` schema for `tarmac submit`:

```yaml
batch_id: exp-v1
project_dir: /path/to/project
on_failure: continue          # continue | stop_batch
notify_on: smart              # smart | batch_only | every_job | failure_only | none
notifier_ref: codex:thread_id # optional notifier preset or preset:target
jobs:
  - name: train-s42
    command: ["uv", "run", "python", "train.py", "--seed", "42"]
    node: gpu-01              # node ID or "auto"
    gpus: 1
    max_retries: 1
  - name: eval-s42
    command: ["uv", "run", "python", "eval.py", "--seed", "42"]
    node: auto
    gpus: 0
    depends_on: ["train-s42"] # job name in this batch or existing job ID
```

Key flags for `tarmac run`:
- `--batch <id>`: Group related jobs together (enables batch-level metrics comparison and coalesced notifications).
- `--name <name>`: Unique readable name within the batch; named jobs reuse a stable `TARMAC_OUTPUT_DIR` for checkpoint recovery.
- `--node <id|auto>`: Target a specific node or let Tarmac pick by `--require` tags, default node, and priority.
- `--gpus <N>`: Number of GPUs (`0` runs in the CPU slot without blocking GPU training).
- `--min-disk <GB>`: Require minimum free disk space on the target node.
- `--after <job_id>`: Comma-separated or repeated upstream job IDs (cycle-checked).
- `--retries <N>`: Automatic retries on business failure (maintenance stops never consume retries).
- `--collect "<glob>"`: Optional fallback glob (e.g. `"*.json,*.png"`) to auto-collect files from `TARMAC_OUTPUT_DIR`.
- `--notify <notifier[:target]>`, `--on-failure <continue|stop_batch>`, `--notify-on <smart|batch_only|every_job|failure_only|none>`.

### 3. Monitor Logs, Metrics & Artifacts

```bash
# Detailed job info (status, GPU UUID, sync_summary, git snapshot, artifacts, failure_reason)
tarmac show --json <job_id>

# View or follow live logs
tarmac logs <job_id>
tarmac logs <job_id> -f

# Pull collected artifacts or remote output files
tarmac pull <job_id> [subpath] -o ./local-out
```

For batch-level horizontal comparison of `test` vs `latest` metrics, query:
```bash
curl -sf http://127.0.0.1:7700/api/batches/<batch_id>/metrics-summary
```

### 4. Queue & Node Control

```bash
tarmac cancel <job_id>
tarmac retry <job_id>
tarmac archive <batch_id>

tarmac node start <node_id>
tarmac node stop <node_id>
tarmac node pause <node_id>
tarmac node resume <node_id>
```

## Zero-Dependency Progress & Test Metrics Reporting

Tarmac injects these environment variables into every job subprocess:
- `TARMAC_JOB_ID`, `TARMAC_JOB_NAME`, `TARMAC_BATCH_ID`
- `TARMAC_OUTPUT_DIR`: Persistent output directory on the Worker (checkpoints, large outputs; browsable and downloadable via `tarmac pull`).
- `TARMAC_ARTIFACTS_DIR`: Lightweight deliverables directory (files written or symlinked here are auto-collected back to Controller on completion).
- `TARMAC_REPORT_URL`: Local HTTP endpoint for reporting progress and metrics.

When instrumenting a user's Python script (only if requested or appropriate), use standard library `urllib.request` with zero third-party dependencies:

```python
import json
import os
import urllib.request


def tarmac_report(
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

# During training (plotted on Observable Plot curves):
# tarmac_report({"train_loss": 0.12, "val_mAP": 0.78}, step=epoch, percent=epoch * 100 / total)
#
# After final evaluation (shown in Test Summary & Batch Comparison table):
# tarmac_report({"test_mAP": 0.874, "test_loss": 0.19}, phase="test")
```

## Safety & Troubleshooting Guidelines

- **Do not start/stop nodes or cancel running jobs** without explicit user authorization.
- **Inspect `failure_reason` first**: `exit 137` indicates suspected host OOM / `SIGKILL` (check RAM or `/dev/shm` DataLoader workers).
- **Check `sync_summary`** via `tarmac show --json <job_id>` to verify exactly which files were synced to remote nodes (no `rsync` or remote `git` required).
- **External GPU busy**: If a job stays queued on an online node, inspect `tarmac node list --json` for `external_busy: true` (a non-Tarmac process is holding VRAM above the configured threshold).
