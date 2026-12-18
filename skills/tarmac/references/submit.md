# Submit jobs

## Single job (`tarmac run`)

```bash
tarmac run -b <batch_id> -n <name> --node <node_id|auto> -- <cmd...>
tarmac run -b <batch_id> -n <step2> --after <upstream_job_id> -- <cmd...>
```

Save `id` and `batch_id` from the submission receipt. For a batch, use `jobs[].id` and `jobs[].name`. Use `tarmac show --full <job_id>` only if you need the command or environment.

Key flags:
- `-b, --batch <id>`: batch ID (auto-generated if omitted).
- `-n, --name <name>`: unique name in batch; reuses a stable `TARMAC_OUTPUT_DIR`.
- `--node <id|auto>`: target node ID or `auto`.
- `-g, --gpus <N>`: optional GPU slots to allocate (defaults to `0`).
- `-w, --work-dir <dir>`: source on the controller. New batches default to the CLI working directory. Appends inherit the stored batch directory even if the CLI moved. Pass `-w ''` for a standalone job.
- `--inject-python`: make the Python SDK available for a one-off command (off by default).
- `--clean`: reset the remote workspace once before sync. This can delete caches and virtual environments. Never use it on a shared local source.
- `--require <tags>`, `--min-vram <MB>`, `--min-disk <GB>`, `-r, --retries <N>`, `--collect "<glob>"`.
- `--on-failure <continue|stop_batch>`, `--notify-self` or `--notify <ref>`, `--notify-on <smart|batch_only|every_job|failure_only|none>`.

Omit retry, failure and notification options to inherit controller defaults. Existing batches retain their own policies. One retry means up to two attempts, including the initial run. Use `--retries 0` to prevent automatic retries. For different projects with the same directory name, give each a distinct `project = "name"` in `.tarmac.toml`. The scheduler reserves the resolved workspace on each node, including during sync.

## Temporary batches

Use either `--ephemeral` (1h) or `--ttl 30m` on `run` or `submit`. In YAML, JSON or HTTP set the top-level `ttl_sec` to a positive whole number of seconds. The clock starts once every job has succeeded or been cancelled. A failed or blocked job keeps the whole batch for investigation. Notifications still follow the batch policy.

Use a fresh batch ID for disposable work. Appends inherit the batch policy. A retry or append clears the old deadline. Inspect `batch.ttl_sec` and `batch.expires_at` (Unix seconds when scheduled) with `tarmac show --batch <batch_id>`. Before cleanup starts, `tarmac edit --batch --ttl 0 <batch_id>` or an explicit unarchive returns the batch to global retention. Pull any needed outputs before expiry.

## Edit a queued or failed job in place

Check `tarmac show <job_id>`. Edit a `failed` job before retrying it, or edit a `queued` job with no `assigned_node` or `execution_id`. A failed job stays failed until you run `tarmac retry <job_id>`. Editing preserves its ID, batch, queue position, notification route and execution history.

```bash
tarmac edit -w /path/to/project <job_id>
tarmac edit --node '' --require ssd -g 1 <job_id>
tarmac edit --retries 1 --env BATCH_SIZE=16 --unset-env DEBUG <job_id> -- uv run python train.py
tarmac history -t <job_id>
```

- `--retries N` sets the automatic retry limit for this job. Each manual retry starts a new run with this limit. Attempt numbers continue across runs. Intermediate failures stay in attempt history and do not trigger final failure notifications.
- `work_dir` is the source for the next run. The previous execution’s `sync_summary.mode` is `local` for direct use, `synced` for remote sync or `no_work_dir` for no project files. Changing the directory also changes which project resources the worker sees.
- `--after name,id` replaces the dependency list. Use `--after ''` to clear it. Set `--collect '*.json'`, `--inject-python` or `--clean` as for `run`. Use `--collect ''`, `--inject-python=false` or `--clean=false` to disable them.
- Omitted settings stay unchanged. After `--`, multiple arguments preserve their boundaries and a single string runs through the shell. Omit `--` and the command to keep the original.
- Clear a node preference with `--node ''` or all required tags with `--require ''`. Repeat `--require` or separate tags with commas. Use `-g`/`--gpus`, `--min-vram` (MB per GPU) and `--min-disk` (GB) as for `run`.
- Repeat `--env KEY=VALUE` or `--unset-env KEY` as needed. The last operation for each key wins. `--env KEY=` sets an empty value.
- `history -t` summarizes revisions newest first. Match an execution's `config_revision` to the revision it used. Full `tarmac history --full <job_id>` JSON includes commands and job environment values. Keep secrets out of shared output.

## Edit a batch in place

```bash
tarmac edit --batch --priority -10 <batch_id>
tarmac edit --batch --on-failure stop_batch --notify-debounce 15 <batch_id>
tarmac edit --batch --notify-self --notify-on batch_only <batch_id>
tarmac edit --batch --project-dir /path/to/project <batch_id>
tarmac edit --batch --ttl 0 <batch_id>
```

Supports `--priority` (signed integer; `0` normal, negative yields to normal batches, updates all queued jobs in the batch), `--on-failure`, `--notify-self` / `--notify name:target`, `--notify-on`, `--notify-debounce` (0–600s), `--project-dir` (for future appends), and `--ttl 0` (return a temporary batch to global retention). For a single queued job, `tarmac edit --priority N <job_id>` updates its scheduling priority without bumping `config_revision`.

For `PATCH /api/jobs/{id}`, set `expected_revision` to the job's current `config_revision`, `expected_attempt` to its `attempt`, and `expected_status` to its `status`. Use the job fields listed below except `name` and `priority`. Maps and lists replace the whole value. Recheck the job on conflict. `GET /api/jobs/{id}/revisions` returns full history.

## Multi-job batch (`tarmac submit`)

```bash
tarmac submit [--priority -10] batch.yaml   # accepts YAML or JSON from file or stdin (-)
tarmac export -f yaml <batch_id>
```

A job inherits the file’s `project_dir` and `priority`, then the stored batch defaults. A job-level `work_dir` or `priority` overrides both (including explicit `priority: 0`). An explicit `work_dir: ""` skips project sync. Relative paths resolve from the CLI working directory. Appends leave the stored defaults unchanged.

Batch submission is atomic. A validation or write failure leaves no new jobs. Forward references within the batch are allowed. A network timeout can leave delivery uncertain, so check the batch before resubmitting. All requested node tags must match.

`tarmac submit` rejects unknown fields.
- Top-level fields: `batch_id`, `project_dir`, `priority`, `on_failure`, `notify_on`, `notifier_ref`, `notify_debounce_sec`, `ttl_sec`, `jobs`
- Job fields: `name`, `command` (string array), `work_dir`, `clean_workspace` (bool), `inject_python` (bool), `node`, `require_tags`, `gpus` (default `0`), `min_vram_mb`, `min_disk_gb`, `collect_glob`, `env`, `priority`, `max_retries`, `depends_on` (job name in batch or job ID)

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
