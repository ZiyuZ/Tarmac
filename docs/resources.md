# Reuse datasets and caches

[Documentation](README.md) · [Jobs and batches](jobs.md) · [简体中文](resources.zh-CN.md)

Resources stay on the execution node across jobs and batches. Use **Projects** for one project's inputs and **Shared** for files used by several projects on the same node. Tarmac never cleans up resources automatically. Purging a batch leaves them in place.

## Upload once and reuse

From your project directory, upload a local CSV and check it from a job on the same Linux node. Replace `worker-01` and the source path with your own. Keep large source files outside the synced project to avoid uploading them twice.

```sh
tarmac resource put --node worker-01 ../data/events.csv events-v1.csv
tarmac resource ls --node worker-01
tarmac run --node worker-01 -- 'wc -l "$TARMAC_PROJECT_RESOURCES_DIR/events-v1.csv"'
```

The resource CLI uses the current directory's project. Jobs use their working directory. Both read `project` from `.tarmac.toml`, then use the directory name if unset. Give projects a distinct, stable name such as `project = "vision-train"` to keep the same resources after renaming a directory.

| Scope | CLI selector | Environment variable | [Python SDK](reporting.md) |
| --- | --- | --- | --- |
| Project | Default or `--project NAME` | `TARMAC_PROJECT_RESOURCES_DIR` | `job.project_resources_dir` |
| Shared on this node | `--shared` | `TARMAC_RESOURCES_DIR` | `job.resources_dir` |

```python
import tarmac as job

if job.project_resources_dir is None:
    raise RuntimeError("Set TARMAC_PROJECT_RESOURCES_DIR to run locally")
data = job.project_resources_dir / "events-v1.csv"
```

Both SDK paths are `pathlib.Path` objects when set and `None` otherwise. For a generated cache, write to a versioned directory and use [dependencies](jobs.md#submit-dependent-jobs) so consumers wait for preparation. Specify the same node for every job. Tarmac does not replicate files between nodes.

## Manage files

In **Resources**, select a connected node to browse, create folders, upload or download a file, or confirm permanent deletion. To upload a directory, use `tarmac resource put`. Uploads do not overwrite existing entries.

Add `--sizes` to `ls` or `projects` to calculate directory sizes on demand.

```sh
tarmac resource projects --node worker-01
tarmac resource ls --node worker-01 --shared
tarmac resource get --node worker-01 events-v1.csv ./copy.csv
```

To move storage, pause dispatch on the node and wait for jobs to finish. Move the resource directory yourself, keeping its `projects/` and `shared/` layout. Then change **Resource directory** in the node's advanced settings. Leaving it blank uses the worker's default `resources` directory. Direct nodes require a relative path. Verify the listing before resuming.
