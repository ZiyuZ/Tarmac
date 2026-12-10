---
name: tarmac
description: Operate Tarmac to submit single jobs or dependent batches, manage local/SSH/direct compute nodes and queues, stream logs, compare metrics, fetch artifacts, and manage background services.
---

# Tarmac Operator Skill

Use this skill to queue, dispatch, and monitor shell commands, builds, evaluations, data pipelines, or training runs across local, SSH, and direct worker nodes managed by **Tarmac**.

## Connection

By default, `tarmac` talks to `http://127.0.0.1:7700`. Override with `-a`/`--address <url>` (accepted before or after any subcommand) or `TARMAC_ADDRESS`.
Always prefer `-j`/`--json` on read/submit commands when parsing output programmatically.

## Core Workflow

### 1. Inspect Nodes & Queue First
Before choosing a node or submitting jobs, check which nodes are online, paused, or have busy resources:

```bash
tarmac status -j
tarmac node list -j
```

### 2. Submit Jobs & Dependent Batches
Every job belongs to a **batch** (omitting `-b`/`--batch` creates a single-task batch). You can append new jobs to an existing batch at any time.

```bash
# Single job on a specific node (any language/runtime shell command)
tarmac run -b exp-v1 -n build-a --node worker-01 -g 0 -j -- \
  ./scripts/run.sh --config a

# Dependent job running after an upstream job succeeds
tarmac run -b exp-v1 -n verify-a --after <upstream_job_id> -g 0 -j -- \
  ./scripts/verify.sh --config a

# Submit a multi-job batch with dependencies from JSON or YAML (file or stdin)
tarmac submit batch.yaml -j

# Export an existing batch back to YAML/JSON for reproducibility
tarmac export exp-v1 -f yaml
```

Example `batch.yaml` schema for `tarmac submit` (both YAML and JSON are strictly validated — unknown fields fail before any request is sent):

```yaml
batch_id: exp-v1
project_dir: /path/to/project
jobs:
  - name: step-1
    command: ["./scripts/run.sh", "--seed", "42"]
    node: worker-01            # node ID or "auto"
    gpus: 0                    # optional: >0 to request GPU slots
  - name: step-2
    command: ["./scripts/eval.sh", "--seed", "42"]
    node: auto
    gpus: 0
    depends_on: ["step-1"]     # job name in this batch or existing job ID
```

Key flags for `tarmac run`:
- `-b, --batch <id>`: Group related jobs together (enables batch-level metrics comparison and coalesced notifications).
- `-n, --name <name>`: Unique readable name within the batch; named jobs reuse a stable `TARMAC_OUTPUT_DIR` for recovery/caching.
- `--node <id|auto>`: Target a specific node or let Tarmac pick by `--require` tags, default node, and priority.
- `-g, --gpus <N>`: Optional GPU slots to allocate (`0` runs in the CPU slot without requiring GPUs).
- `--min-vram <MB>`: Optional minimum free VRAM when requesting GPUs.
- `--min-disk <GB>`: Require minimum free disk space on the target node.
- `-w, --work-dir <dir>`: Working / project directory (defaults to cwd).
- `--after <job_id>`: Comma-separated or repeated upstream job IDs (cycle-checked).
- `-r, --retries <N>`: Automatic retries on non-zero exit (maintenance stops never consume retries).
- `--collect "<glob>"`: Optional fallback glob (e.g. `"*.json,*.png"`) to auto-collect files from `TARMAC_OUTPUT_DIR`.
- `--notify <notifier[:target]>`, `--on-failure <continue|stop_batch>`, `--notify-on <smart|batch_only|every_job|failure_only|none>`.

### 3. Monitor Logs, Metrics & Artifacts

```bash
# Detailed job info (status, assigned resources, sync_summary, git snapshot, artifacts, failure_reason)
tarmac show -j <job_id>

# View or follow live logs
tarmac logs <job_id>
tarmac logs <job_id> -f

# Pull collected artifacts or remote output files
tarmac pull <job_id> [subpath] -o ./local-out
```

For batch-level horizontal comparison of `test` vs `latest` metrics, query:
```bash
curl -sf "${TARMAC_ADDRESS:-http://127.0.0.1:7700}/api/batches/<batch_id>/metrics-summary"
```

### 4. Queue, Node & Service Control

```bash
tarmac cancel <job_id>
tarmac retry <job_id>
tarmac reorder <job_id> --front   # or --back, --up, --down, --pos <N>
tarmac archive <batch_id>

# Register a standalone direct worker node (no SSH required)
tarmac node add --id shared-01 --kind direct --url http://host:7701 --password <pwd>
tarmac node start <node_id>
tarmac node stop <node_id>
tarmac node pause <node_id>
tarmac node resume <node_id>

# Inspect or restart background controller/worker daemons
tarmac service status
tarmac service restart server     # or worker
```

## Zero-Dependency Progress & Metrics Reporting

Tarmac injects these environment variables into every job subprocess:
- `TARMAC_JOB_ID`, `TARMAC_JOB_NAME`, `TARMAC_BATCH_ID`
- `TARMAC_OUTPUT_DIR`: Persistent output directory on the Worker (large outputs, checkpoints; browsable and downloadable via `tarmac pull`).
- `TARMAC_ARTIFACTS_DIR`: Lightweight deliverables directory (files written or symlinked here are auto-collected back to Controller on completion).
- `TARMAC_REPORT_URL`: Local HTTP endpoint for reporting progress and numeric metrics.

Any language or shell script can report progress and metrics with a plain HTTP JSON POST (ignore errors so reporting never breaks the job):

```bash
# During execution (plotted as live metric curves):
if [ -n "$TARMAC_REPORT_URL" ]; then
  curl -sfm 2 -X POST "$TARMAC_REPORT_URL" \
    -H 'Content-Type: application/json' \
    -d '{"phase":"train","step":10,"percent":50,"message":"step 10","metrics":{"loss":0.12,"score":0.85}}' \
    >/dev/null || true
fi

# Final summary (shown in Test / Final Summary & Batch Comparison table):
if [ -n "$TARMAC_REPORT_URL" ]; then
  curl -sfm 2 -X POST "$TARMAC_REPORT_URL" \
    -H 'Content-Type: application/json' \
    -d '{"phase":"test","metrics":{"accuracy":0.91,"latency_ms":14.2}}' \
    >/dev/null || true
fi
```

## Safety & Troubleshooting Guidelines

- **Do not start/stop nodes or cancel running jobs** without explicit user authorization.
- **Inspect `failure_reason` first**: `exit 137` indicates suspected host OOM / `SIGKILL`.
- **Check `sync_summary`** via `tarmac show -j <job_id>` to verify exactly which files were synced to remote nodes (no `rsync` or remote `git` required).
- **Queued on an online node**: Inspect `tarmac node list -j` for paused state, disk space, or (for GPU jobs) `external_busy: true` when a non-Tarmac process is holding VRAM above the configured threshold.
