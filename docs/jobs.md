# Jobs and batches

[Quick start](../README.md) · [简体中文](jobs.zh-CN.md)

## Run a command remotely

From your project directory, check the available [workers](setup.md) and choose a node. Here `worker-01` has a GPU and uv installed.

```sh
tarmac node ls -t
tarmac run -t --node worker-01 -g 1 -- uv run python train.py
```

The controller syncs project changes before dispatch. Omit `-g 1` for a CPU job. Use the job ID returned by `run` to follow logs with `tarmac logs -f <job_id>`. If a job stays queued, `tarmac diagnose <job_id>` explains what it is waiting for.

## Submit dependent jobs

Save this as `batch.yaml`. The second job runs only after the first succeeds.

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

For a project on a remote worker, set `project_dir` to the project’s absolute path on the controller and replace the example commands and nodes. To have an agent resume after completion, [configure the callback](../skills/tarmac/SKILL.md#notify-the-requesting-agent-on-completion) and use `tarmac submit --notify-self batch.yaml` in place of the submit command above.

## Inspect results

`tarmac result <job_id>` returns the current attempt’s measurements, conclusion and artifacts. For jobs that [report metrics](reporting.md), compare runs with `tarmac compare --objective val/loss --goal min <batch_id>`.

After a retry, use `tarmac logs --list-attempts <job_id>` and `tarmac logs --attempt 1 --tail 40 <job_id>` to inspect the first execution. Retrieve files with `tarmac pull -o ./out <job_id>`. Retries share the output directory, so check which attempt wrote the files.
