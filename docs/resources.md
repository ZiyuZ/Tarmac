# Reuse datasets and caches

[Documentation](README.md) · [Jobs and batches](jobs.md) · [简体中文](resources.zh-CN.md)

Give a file or directory a name on the execution node. Jobs can use that name whether you uploaded the data or registered a path already on the node. Resources survive batch cleanup. Tarmac does not copy them between nodes.

## Find and use a resource

From the project directory, check what a job on `worker-01` can use. Replace the node ID and resource name with your own.

```sh
tarmac resource ls --node worker-01
tarmac resource path --node worker-01 -t imagenet
```

The root listing combines project and shared resources. A project resource takes precedence over a shared resource with the same name. Two resources with the same name in one scope cause an error. Use `--shared` to inspect only shared resources. Add `--query TEXT` to filter a listing or `--paths` to get a JSON map of names to absolute node paths.

The [Python SDK](reporting.md) looks up an exact top-level name and returns a `pathlib.Path`. Append subpaths to the result. A missing name raises `KeyError`.

```python
from tarmac import resources

train = resources.path("imagenet") / "train"
```

Each execution receives a snapshot of visible names in `TARMAC_RESOURCES` as a JSON object. Changes apply to future executions. Check that the job can read the expected version at the resolved path.

## Add data

In **Resources**, choose **Projects** or **Shared**. Upload a local file or register an absolute path on the node. The CLI also supports uploading a directory.

```sh
tarmac resource put --node worker-01 ../data/events.csv events-v1.csv
tarmac resource promote <job_id> checkpoints/best.pt base-ckpt.pt
tarmac resource add --node worker-01 imagenet /datasets/imagenet
tarmac resource add --node worker-01 --shared bert /models/bert
```

Writes default to the current project. Use `--project NAME` or `--shared` to choose another scope. The CLI uses the current directory, and jobs use their working directory. Both read `project` from `.tarmac.toml`, otherwise the directory name. Choose a stable name such as `project = "vision-train"` to keep access after a directory rename.

For a **new cache**, write to a versioned directory under one of the following roots. Both SDK values are `pathlib.Path` objects or `None` when unset. Pin the producer and consumers to the same node and set [dependencies](jobs.md#submit-dependent-jobs) so readers wait for the cache.

| Scope | Environment variable | Python |
| --- | --- | --- |
| Project | `TARMAC_PROJECT_RESOURCES_DIR` | `resources.project_dir` |
| Shared on this node | `TARMAC_RESOURCES_DIR` | `resources.shared_dir` |

## Manage files and registrations

**Managed files** can be browsed, downloaded or deleted on a connected node. Uploads refuse to overwrite files. To relocate storage, pause dispatch, wait for jobs to finish, move the directory with its `projects/` and `shared/` layout intact, then update **Resource directory** in the node's advanced settings. Direct nodes require a relative path.

**Registered paths** can be managed offline. Registration saves the path without checking or copying files. Avoid job outputs and resettable workspaces because registration does not protect files from cleanup at their original location.

```sh
tarmac resource ls --node worker-01 --external --all
tarmac resource add --node worker-01 --replace imagenet /new/path
```

To remove just the reference, use **Unregister** or `tarmac resource unlink --node worker-01 imagenet`. **Deleting the original files is permanent.** This separate action requires confirmation on a connected local or SSH Linux worker. Deletion is blocked for overlapping references, managed storage and any resource actively used by running jobs (matched by command/env path references and live Linux process open files, working directories and memory maps); unrelated sibling resources in the same project can still be removed.

## Check storage usage

In **Resources**, opening a node with no cached measurement triggers one automatic background scan; after that, results are persisted in SQLite across controller restarts and refreshed on demand. On the **Storage** tab, switch between nodes and **Controller (global)** from the top selector, inspect the interactive treemap to drill down from categories to individual jobs or resources, and browse **Job outputs** and **Managed resources** separately below.

- **Controller** counts local job logs, including retries, and collected artifacts.
- **Node** counts job outputs separately from managed project resources (measured per item inside each project) and shared resources. Retries that share an output directory count it once.
- **Include referenced paths** is available on local and SSH nodes (remembered per browser). Scans skip overlapping registrations and display external sizes separately, outside the managed total.

Scans never delete files. They sum the logical sizes of regular files, excluding the database and code workspaces. Hard links can make the sum differ from physical disk usage.
