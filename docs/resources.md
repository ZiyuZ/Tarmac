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

## Register files already on the node

In **Resources → External** or with the CLI, give an existing file or directory a name. The controller saves its absolute path even when the node is offline. Tarmac does not check, copy, browse or download these files.

```sh
tarmac resource add --node worker-01 imagenet /datasets/imagenet
tarmac resource add --node worker-01 --shared bert /models/bert
tarmac resource ls --node worker-01 --external --all --query image
```

Each job receives the current paths at dispatch as a JSON object in `TARMAC_EXTERNAL_RESOURCES`. In Python, `job.external_resources["imagenet"]` and `job.external_resources["shared/bert"]` return `pathlib.Path` values. The dictionary is empty when unset. Check access and the dataset version before use.

After moving files, run `tarmac resource add --node worker-01 --replace imagenet /new/path`. To remove just the registration, run `tarmac resource unlink --node worker-01 imagenet`. Jobs already dispatched keep their original paths.

Deleting the node removes its registrations and leaves the original files in place. Registration cannot protect files from cleanup at their original location. Avoid job output and resettable workspaces. Each project and the shared scope have separate 60 KiB limits on the JSON-encoded path map.

## Manage uploaded files

In **Resources**, select a connected node to browse, create folders, upload or download a file, or confirm permanent deletion. To upload a directory, use `tarmac resource put`. Uploads do not overwrite existing entries.

Use `ls --query TEXT` to filter names and paths, or `ls --paths` to get a JSON map of names to absolute paths in one scope. Both work with `--external`. For managed files, add `--sizes` to `ls` or `projects` to calculate directory sizes on demand.

```sh
tarmac resource projects --node worker-01
tarmac resource ls --node worker-01 --shared
tarmac resource get --node worker-01 events-v1.csv ./copy.csv
```

To move storage, pause dispatch on the node and wait for jobs to finish. Move the resource directory yourself, keeping its `projects/` and `shared/` layout. Then change **Resource directory** in the node's advanced settings. Leaving it blank uses the worker's default `resources` directory. Direct nodes require a relative path. Verify the listing before resuming.
