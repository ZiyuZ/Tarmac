# Jobs and batches

[Documentation](README.md) · [Quick start](../README.md) · [简体中文](jobs.zh-CN.md)

Every job belongs to a batch. By default `run` creates one. Use `-b` to select a batch and `-n` for a unique name within it. Use job IDs for logs and batch IDs for comparisons. Replace angle brackets with actual values.

## Run a command remotely

From your project directory, check the available [workers](setup.md) and choose a node. Here `worker-01` has a GPU and uv installed.

```sh
tarmac node ls -t
tarmac run -t --node worker-01 -g 1 -- uv run python train.py
```

The controller syncs project changes before dispatch. Omit `-g 1` for a CPU job. Use the job ID returned by `run` to follow logs with `tarmac logs -f <job_id>`. If a job stays queued, `tarmac diagnose <job_id>` explains what it is waiting for.

Omit `--node` for automatic placement. Use `--require dataset-a,ssd` to require both tags and `--min-vram 16384` for 16 GiB free on each requested card. Set `--retries 1` for one additional attempt or omit it to inherit the default.

## Which files run?

`run` starts a new batch in the current directory. Appending to a batch inherits its `project_dir`. Use `-w DIR` to choose another source for a job, or `-w ''` to run without project files. The controller needs access to this directory. Local jobs use the source files directly. Remote sync happens at dispatch, so edits made while a job waits can affect what runs.

Optionally add `.tarmac.toml` at the project root. Give projects with identical directory names distinct `project` values to separate their remote workspaces.

```toml
project = "vision-train"
sync_exclude = [".venv/", "checkpoints/", ".env"]
```

The syncer reads the root `.gitignore` and applies `sync_exclude`. Sync transfers regular files only. It skips symlinks and directories named `.git`, `.tarmac`, `.cache` or `.local`. Check that required inputs are included and secrets excluded. Use `--clean` carefully because it resets the remote workspace before syncing.

For inputs used across runs, [upload a dataset or prepare a cache](resources.md) on the target node once.

## Submit dependent jobs

Save this as `batch.yaml`. The second job runs only after the first succeeds. Change `batch_id` for a fresh trial to avoid name collisions.

```yaml
batch_id: smoke-test
jobs:
  - name: prepare
    node: local
    command: ["echo preparing"]
  - name: verify
    node: local
    command: ["echo verified"]
    depends_on: [prepare]
```

```sh
tarmac submit batch.yaml
tarmac show -t smoke-test
tarmac result smoke-test
```

The batch is complete when both jobs show `succeeded`. If submission times out, check the batch before trying again. See the [batch schema](../skills/tarmac/references/submit.md) for all fields.

Set `project_dir` to the project’s absolute path on the controller. Each job inherits it unless it specifies `work_dir`. If both are omitted on append, the stored batch directory applies. To have an agent resume after completion, [configure the callback](../skills/tarmac/references/callbacks.md) and use `tarmac submit --notify-self batch.yaml` in place of the submit command above.

## Change the notification recipient

To hand off a queued or running batch to the current Orca chat or Paseo agent, run the following commands in the receiving session.

```sh
tarmac edit --batch --notify-self <batch_id>
tarmac show --batch <batch_id>
```

For another session, replace `--notify-self` with `--notify orca:<session-id>` or `--notify paseo:<agent-id>`. Check `batch.notifier_ref` and `batch.notify_on`. The policy stays unchanged, including `none`, unless you specify `--notify-on`. The change affects future deliveries only. Running jobs continue and queued jobs keep their positions.

Open **Batch settings** from the batch **…** menu (or use `tarmac edit --batch`) to edit batch priority (`--priority`), failure handling (`--on-failure`), the notification channel/recipient (`--notify`), policy (`--notify-on`), smart alert window (`--notify-debounce`), and project directory (`--project-dir`, applied to future appends without an explicit directory). Use `tarmac edit --batch --notify-on batch_only <batch_id>` to change just the policy and keep the recipient.

## Change queue order

In the dashboard, `#N` shows a job’s global queue position. Use the arrows beside a job or the batch’s **…** menu to move it. For a quick check, move a single job to the front, or put it first within its batch before moving the batch.

```sh
tarmac reorder --front <job_id>                 # first across all batches
tarmac reorder --within-batch --front <job_id>  # first within this batch
tarmac reorder --batch --front <batch_id>       # move the batch to the front
```

Use `--back` to move to the end. A batch move preserves internal order and affects only jobs currently awaiting dispatch. Running jobs continue. Dependencies and resource requirements still apply.

For a background batch that should keep yielding to future normal batches, set a negative priority (default is `0`; negative is lower, positive is higher):

```sh
tarmac run --priority -10 -b sweep -- uv run python train.py
tarmac submit --priority -10 sweep.yaml
tarmac edit --batch --priority -10 <batch_id>
```

Jobs appended later without `--priority` inherit the batch's priority. Changing a batch's priority updates all queued jobs awaiting dispatch in that batch.

## Pause and resume a batch

To run a quick check first, choose **Pause batch** from the original batch’s **…** menu. The controller holds pending jobs, new submissions to the batch and retries. Jobs already sent to workers continue. Other batches can still run.

```sh
tarmac pause <batch_id>
tarmac resume <batch_id>
```

The pause survives restarts. You can reorder jobs while paused. Resuming uses the current order. To stop a running job, use `tarmac cancel <job_id>`.

## Edit and retry a job

Edit a failed job or a queued job with no assigned node or execution ID. In the web app, choose **Run details → Edit job**. A failed job stays failed until you click **Retry** or run `tarmac retry <job_id>`. The job keeps its ID, batch, queue position, notification settings and execution history. Only specified fields change. Use `--after` to replace dependencies.

```sh
tarmac edit --work-dir /path/to/project <job_id>
tarmac edit --retries 1 -g 1 --env BATCH_SIZE=16 <job_id> -- uv run python train.py
tarmac history -t <job_id>
```

`--retries 1` allows one extra attempt after a failure. Use `0` to disable automatic retries. A manual retry resets the allowance and keeps attempt numbers increasing. Intermediate failures do not trigger final failure notifications. Set the default for new jobs (0–10) in **Settings** or with `tarmac settings --default-max-retries 1`.

Omit `--` and the command to keep the current command. Each execution records the `config_revision` it used. `history -t` lists revisions and their attempts, newest revision first. Omit `-t` for full JSON, including commands and job environment values. Redact secrets before sharing.

## Inspect results

`tarmac result <job_id>` returns the current attempt’s measurements, conclusion and artifacts. For jobs that [report metrics](reporting.md), compare runs with `tarmac compare --objective val/loss --goal min <batch_id>`.

Add `--baseline <job_id>` to `compare` for numeric differences. Use `--full` with `result` or `compare` for reported configuration and all metric summaries.

After a retry, use `tarmac logs --list-attempts <job_id>` and `tarmac logs --attempt 1 --tail 40 <job_id>` to inspect the first execution. Retrieve files with `tarmac pull -o ./out <job_id>`. Retries share the output directory, so check which attempt wrote the files.

Comparison requires at least two jobs. The example above only prints text. For validation loss, choose a batch that reported `val/loss`. An objective selects a whole observation at its best value. Individual column extrema may come from different epochs.

For stalled jobs, retries or disk cleanup, see [troubleshooting and retention](operations.md).
