---
name: tarmac
description: Operate Tarmac CLI to queue, dispatch, monitor, and debug jobs or dependent batches across local, SSH, and direct worker nodes.
---

# Tarmac

Always pass `-j` (`--json`) when parsing output. Controller URL defaults to `http://127.0.0.1:7700`; override with `-a <url>` (before or after subcommand) or `TARMAC_ADDRESS`.

## 1. Check Cluster State First

```bash
tarmac status -j
tarmac node ls -j
```

Verify target node has `status: "online"`, `paused: false`, free disk, and (for GPU jobs) free GPUs without `external_busy: true`.

## 2. Submit Jobs

### Single job (`tarmac run`)

```bash
tarmac run -b <batch_id> -n <name> --node <node_id|auto> -g 0 -j -- <cmd...>
tarmac run -b <batch_id> -n <step2> --after <upstream_job_id> -g 0 -j -- <cmd...>
```

Key flags:
- `-b, --batch <id>`: batch ID (auto-generated if omitted).
- `-n, --name <name>`: unique name in batch; reuses a stable `TARMAC_OUTPUT_DIR`.
- `--node <id|auto>`: target node ID or `auto`.
- `-g, --gpus <N>`: **defaults to `1`**. Always pass `-g 0` for CPU-only jobs.
- `-w, --work-dir <dir>`: project directory (defaults to cwd; synced to remote nodes respecting `.gitignore`).
- `--after <id>`: upstream job dependency (repeatable or comma-separated).
- `--require <tags>`, `--min-vram <MB>`, `--min-disk <GB>`, `-r, --retries <N>`, `--collect "<glob>"`.
- `--on-failure <continue|stop_batch>`, `--notify <ref>`, `--notify-on <smart|batch_only|every_job|failure_only|none>`.

### Multi-job batch (`tarmac submit`)

```bash
tarmac submit batch.yaml -j     # accepts YAML or JSON from file or stdin (-)
tarmac export <batch_id> -f yaml
```

`tarmac submit` validates strictly and rejects unknown fields before sending any request:
- Top-level fields: `batch_id`, `project_dir`, `on_failure`, `notify_on`, `notifier_ref`, `notify_debounce_sec`, `jobs`
- Job fields: `name`, `command` (string array), `work_dir`, `node` (NOT `node_req`), `require_tags`, `gpus`, `min_vram_mb`, `min_disk_gb`, `collect_glob`, `env`, `priority`, `max_retries`, `depends_on` (job name in batch or job ID)

```yaml
batch_id: exp-v1
project_dir: /path/to/project
jobs:
  - name: build
    command: ["./scripts/build.sh"]
    node: worker-01
    gpus: 0
  - name: eval
    command: ["./scripts/eval.sh"]
    node: auto
    gpus: 0
    depends_on: ["build"]
```

## 3. Monitor, Debug & Fetch Outputs

```bash
tarmac show -j <job_id>                  # status, failure_reason, sync_summary, artifacts
tarmac logs <job_id>                     # full log (-f to follow)
tarmac pull <job_id> [subpath] -o ./out  # download artifacts or output files
```

## 4. Queue, Node & Service Control

```bash
tarmac cancel <job_id>
tarmac retry <job_id>                    # terminal jobs only
tarmac reorder <job_id> --front          # or --back, --up, --down, --pos <N>
tarmac archive <batch_id>

tarmac node add --id <id> --kind direct --url http://host:7701 --password <pwd>
tarmac node start|stop|pause|resume <node_id>

tarmac service status
tarmac service restart server|worker
```

## 5. In-Job Environment & Metrics Reporting

Every job receives:
- `TARMAC_JOB_ID`, `TARMAC_JOB_NAME`, `TARMAC_BATCH_ID`
- `TARMAC_OUTPUT_DIR`: persistent job output directory (fetchable via `tarmac pull`).
- `TARMAC_ARTIFACTS_DIR`: lightweight deliverables auto-collected on completion.
- `TARMAC_REPORT_URL`: HTTP endpoint for progress/metrics (`POST` JSON, ignore errors):

```json
{"phase": "train", "step": 10, "percent": 50, "message": "epoch 1", "metrics": {"loss": 0.12}}
```

Use `"phase": "test"` for final evaluation metrics shown in batch comparison tables.

## Rules & Gotchas

- Do not start/stop nodes or cancel running jobs without explicit user approval.
- `-g` / `gpus` defaults to `1`: forgetting `-g 0` (`gpus: 0`) on non-GPU jobs leaves them stuck in `queued` on CPU-only nodes.
- On failure, inspect `failure_reason` and `sync_summary` in `tarmac show -j <job_id>` first (`exit 137` indicates OOM / `SIGKILL`).
- For `tarmac submit`, use only the documented fields above (`node`, not `node_req`).
