# Submit jobs

## Single job (`tarmac run`)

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
- `--inject-python`: make the Python SDK available for a one-off command (off by default).
- `--clean`: reset remote workspace before syncing (clean start, wipes stale `.venv`/caches).
- `--require <tags>`, `--min-vram <MB>`, `--min-disk <GB>`, `-r, --retries <N>`, `--collect "<glob>"`.
- `--on-failure <continue|stop_batch>`, `--notify-self` or `--notify <ref>`, `--notify-on <smart|batch_only|every_job|failure_only|none>`.

Omit retry, failure and notification options to inherit controller defaults. Existing batches retain their own policies. One retry means up to two attempts, including the initial run. Use `--retries 0` to prevent automatic retries. For different projects with the same directory name, give each a distinct `project = "name"` in `.tarmac.toml`. The scheduler reserves the resolved workspace on each node, including during sync.

## Multi-job batch (`tarmac submit`)

```bash
tarmac submit batch.yaml        # accepts YAML or JSON from file or stdin (-)
tarmac export -f yaml <batch_id>
```

Batch submission is atomic. A validation or write failure leaves no new jobs. Forward references within the batch are allowed. A network timeout can leave delivery uncertain, so check the batch before resubmitting. All requested node tags must match.

`tarmac submit` rejects unknown fields.
- Top-level fields: `batch_id`, `project_dir`, `on_failure`, `notify_on`, `notifier_ref`, `notify_debounce_sec`, `jobs`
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
