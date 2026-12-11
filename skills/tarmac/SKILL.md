---
name: tarmac
description: Operate Tarmac CLI to queue, dispatch, monitor, and debug jobs or dependent batches across local, SSH, and direct worker nodes.
---

# Tarmac

All query and control commands output JSON by default (pass `-t` / `--text` for human-readable output). Controller URL defaults to `http://127.0.0.1:7700`; override with `-a <url>` (before or after subcommand) or `TARMAC_ADDRESS`.

## 1. Check Cluster State First

```bash
tarmac status
tarmac node ls
```

Verify target node has `status: "online"`, `paused: false`, free disk, and (for GPU jobs) free GPUs without `external_busy: true`.

## 2. Submit Jobs

### Single job (`tarmac run`)

```bash
tarmac run -b <batch_id> -n <name> --node <node_id|auto> -- <cmd...>
tarmac run -b <batch_id> -n <step2> --after <upstream_job_id> -- <cmd...>
```

Key flags:
- `-b, --batch <id>`: batch ID (auto-generated if omitted).
- `-n, --name <name>`: unique name in batch; reuses a stable `TARMAC_OUTPUT_DIR`.
- `--node <id|auto>`: target node ID or `auto`.
- `-g, --gpus <N>`: optional GPU slots to allocate (defaults to `0`).
- `-w, --work-dir <dir>`: project directory (defaults to cwd; synced to remote nodes respecting `.gitignore`).
- `--clean`: reset remote workspace before syncing (clean start, wipes stale `.venv`/caches).
- `--require <tags>`, `--min-vram <MB>`, `--min-disk <GB>`, `-r, --retries <N>`, `--collect "<glob>"`.
- `--on-failure <continue|stop_batch>`, `--notify <ref>`, `--notify-on <smart|batch_only|every_job|failure_only|none>`.

### Multi-job batch (`tarmac submit`)

```bash
tarmac submit batch.yaml        # accepts YAML or JSON from file or stdin (-)
tarmac export <batch_id> -f yaml
```

`tarmac submit` validates strictly and rejects unknown fields before sending any request:
- Top-level fields: `batch_id`, `project_dir`, `on_failure`, `notify_on`, `notifier_ref`, `notify_debounce_sec`, `jobs`
- Job fields: `name`, `command` (string array), `work_dir`, `clean_workspace` (bool), `node` (NOT `node_req`), `require_tags`, `gpus` (default `0`), `min_vram_mb`, `min_disk_gb`, `collect_glob`, `env`, `priority`, `max_retries`, `depends_on` (job name in batch or job ID)

```yaml
batch_id: exp-v1
project_dir: /path/to/project
jobs:
  - name: build
    command: ["./scripts/build.sh"]
    node: worker-01
  - name: eval
    command: ["./scripts/eval.sh"]
    node: auto
    depends_on: ["build"]
```

## 3. Monitor, Debug & Fetch Outputs

```bash
tarmac show <job_id>                     # status, failure_reason, sync_summary, artifacts
tarmac logs <job_id>                     # full log (-f to follow)
tarmac pull <job_id> [subpath] -o ./out  # download artifacts or output files
```

### Auto-notify the agent when a job/batch finishes

Instead of polling, register a notifier and attach it to the batch. When the batch ends (or fails) Tarmac calls back, so the agent session can be woken up.

1. Register a notifier (one-time; or use the Web UI notifier settings). Kinds: `webhook` (POST JSON to `url`) and `command` (runs `command_template` via `bash -lc`, Go template over the payload, JSON payload also on stdin):
   ```bash
   curl -X POST $TARMAC_URL/api/notifiers -H 'Content-Type: application/json' -d '{
     "name":"agent","kind":"command","enabled":true,
     "config":{"command_template":"my-agent-cli send --session {{.Target}} \"{{.Message}}\""}}'
   curl -X POST $TARMAC_URL/api/notifiers/agent/test   # verify delivery
   ```
2. Submit with the reference `<name>` or `<name>:<target>` (target, e.g. your session ID, is passed as `{{.Target}}`):
   ```bash
   tarmac run --notify agent:<session_id> --notify-on batch_only -- python train.py
   ```
   Batch YAML: `notifier_ref: agent:<session_id>`, `notify_on: smart`, `notify_debounce_sec: 30`.
3. Payload fields: `event_type` (`failure_batch|batch_summary|job_done`), `batch_id`, `target`, `message`, `jobs`, `failed_count`, `succeeded_count`, `timestamp`. After the callback, inspect with `tarmac show <job_id>` / `tarmac logs <job_id>`.

Policies (`--notify-on`): `smart` (coalesced failure alerts + summary), `batch_only`, `every_job`, `failure_only`, `none`.

## 4. Queue, Node & Service Control

```bash
tarmac cancel <job_id>
tarmac retry <job_id>                    # terminal jobs only
tarmac reorder <job_id> --front          # or --back, --up, --down, --pos <N>
tarmac archive <batch_id>
tarmac unarchive <batch_id>
tarmac node add --id <id> --kind direct --url http://host:7701 --password <pwd>
tarmac node start|stop|pause|resume <node_id>

tarmac service status
tarmac service start|stop|restart server|worker
tarmac service logs server|worker [-f] [-n 100]   # Linux (journalctl)
```

## 5. In-Job Environment & Reporting Contract

Every job receives:
- `TARMAC_JOB_ID`, `TARMAC_JOB_NAME`, `TARMAC_BATCH_ID`
- `TARMAC_OUTPUT_DIR`: persistent job output directory (fetchable via `tarmac pull`).
- `TARMAC_ARTIFACTS_DIR`: lightweight deliverables auto-collected on completion (shown in Web UI `Files` tab & fetched by `tarmac pull`).
- `TARMAC_REPORT_URL`: HTTP endpoint for structured reporting (`POST` JSON, ignore errors).

Keep **progress**, **status messages**, and **metrics** strictly separate — each drives a different UI surface and partial payloads merge without overwriting other fields:

1. **Progress** (frequent updates → drives the progress bar & step counter):
   ```bash
   curl -sS -X POST "$TARMAC_REPORT_URL" -H 'Content-Type: application/json' \
     -d '{"percent": 45, "step": 7}'
   ```
   - Do **not** put `"epoch 7, 45%"` into `message`.
2. **Status Message** (rare, stage transitions only → short status hint next to progress):
   ```bash
   curl -sS -X POST "$TARMAC_REPORT_URL" -H 'Content-Type: application/json' \
     -d '{"message": "evaluating"}'
   ```
3. **Metrics** (only when numeric metrics are actually computed → plotted in `Metrics` chart/table, never send empty `metrics` if only updating progress):
   - `phase: "train"` (default) → plotted as time-series curves & rows in the Job Detail `Metrics` tab and `Latest` column in Batch Compare:
     ```bash
     curl -sS -X POST "$TARMAC_REPORT_URL" -H 'Content-Type: application/json' \
       -d '{"phase": "train", "step": 7, "metrics": {"loss": 0.62, "val/AP": 0.83}}'
     ```
   - `phase: "test"` (or `"summary"`) → aggregated into **Test Summary** cards & **Test / Final** columns in Batch Compare:
     ```bash
     curl -sS -X POST "$TARMAC_REPORT_URL" -H 'Content-Type: application/json' \
       -d '{"phase": "test", "metrics": {"test/AP": 0.87, "test/loss": 0.19}}'
     ```
4. **Logs**: print normal text output to `stdout`/`stderr` (streamed to `Logs` tab); write deliverable files to `$TARMAC_ARTIFACTS_DIR`.
## Rules & Gotchas

- Do not start/stop nodes or cancel running jobs without explicit user approval.
- `gpus` defaults to `0` (CPU-only); pass `-g N` / `gpus: N` when a job needs GPU slots.
- On failure, inspect `failure_reason` and `sync_summary` in `tarmac show <job_id>` first (`exit 137` indicates OOM / `SIGKILL`).
- For `tarmac submit`, use only the documented fields above (`node`, not `node_req`).
