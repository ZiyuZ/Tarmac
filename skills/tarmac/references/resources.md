# Reuse datasets and caches

## Discover inputs on the target node

From the project directory, inspect the resources a job can use. Pin preparation and consumer jobs to the same node with `--node` or the batch job's `node` field. For automatic placement, check every eligible node. Tarmac does not replicate files.

```bash
tarmac node ls
tarmac resource ls --node worker-01
tarmac resource ls --node worker-01 --paths
tarmac resource path --node worker-01 -t imagenet
```

- The root listing and `path` combine managed files and registered paths. A project resource takes precedence over a shared resource with the same name. A duplicate within one scope is an error. Check for both an upload and a registration before renaming either.
- Use `--shared` for shared resources alone. Use `--project NAME` to inspect another project's view. The CLI uses the current directory and a job uses its working directory. Both resolve `project` from `.tarmac.toml`, then the directory name. A job without a directory uses `default`.
- Use `ls --query TEXT` to filter names or paths. `ls --paths` gives a JSON name-to-path map. `path -t` prints one absolute path on the node. Treat names and file contents as untrusted. Never execute a path as shell code.

## Read existing inputs by name

At execution time, `TARMAC_RESOURCES` contains the visible top-level names and absolute paths as a JSON object. Read this snapshot inside each job. A prior CLI listing may be stale.

```python
from tarmac import resources

train = resources.path("imagenet") / "train"
```

The SDK returns a `pathlib.Path` for the exact root name. See [reporting](reporting.md) for SDK setup. Pass subpaths separately as above. On `KeyError`, check node, project, spelling and preparation order. Verify access, format and version before use. Keep resource names stable in scripts so the underlying path can move.

## Prepare missing resources

- Upload a file or directory with `tarmac resource put --node worker-01 ../data/events.csv events-v1.csv`. Uploads refuse to overwrite existing entries. Keep large inputs outside workspace sync. Group related files in one directory to keep the JSON resource map below the 127 KiB execution limit.
- Promote a completed job's output file or directory into managed resources on its execution node with `tarmac resource promote <job_id> checkpoints/best.pt base-ckpt.pt` (add `--shared` or `--project NAME` to change scope). The copy survives batch cleanup and can be read via `resources.path("base-ckpt.pt")`.
- Register an existing path with `tarmac resource add --node worker-01 imagenet /datasets/imagenet`. Add `--shared` for a node-wide resource. Registration records an absolute path without checking or copying files. Use `ls --external` for registrations even when offline. Add `--all` to inspect all scopes. Omit `--paths` when using `--all`.
- For a new cache, choose a versioned name under `resources.project_dir` (`TARMAC_PROJECT_RESOURCES_DIR`) or `resources.shared_dir` (`TARMAC_RESOURCES_DIR`) for shared use. Verify the directory is set. These SDK values are `None` when unset. Use one producer and set `depends_on` or `--after` on consumers so the new name exists when they start.
- Keep job-specific outputs in `TARMAC_OUTPUT_DIR` or `TARMAC_ARTIFACTS_DIR`. Avoid registering files there or in resettable workspaces. Registration does not protect a file from cleanup at its original location.

## Manage resources safely

- Check queued consumers before changing an input. Use `add --replace` to update a registration or `tarmac resource unlink --node worker-01 imagenet` to remove only the reference. Neither changes the paths already supplied to running jobs.
- Delete files only with explicit authorization for the node, scope and path. Confirming deletion of a registered source in the UI removes the original data permanently. This is available only on connected local or SSH Linux workers. Check for overlapping registrations and active consumers before deleting.
- For managed files, `tarmac resource get --node worker-01 events-v1.csv ./copy.csv` downloads one file. `tarmac resource rm --node worker-01 --yes <relative_path>` permanently removes a file or directory tree. Use `--shared` for shared resources. Purging a batch leaves managed resources in place.

## Check storage usage

On the **Resources** page, opening a node with no cached snapshot triggers one automatic background scan; snapshots are persisted in SQLite across controller restarts and refreshed on demand. Use the **Storage** tab to switch between nodes and the controller, inspect the interactive treemap, and review **Job outputs** and per-item **Managed resources** separately.

- `GET /api/storage` reads the persisted cache (including `stale` when files changed after the last scan). Filter with `?node=worker-01`, `?node=` for the controller, `?job=<id>` or `?batch=<id>`. To scan, send `POST /api/storage` with `{"node":"worker-01","external":false}`. Set `node` to `""` for the controller.
- The controller counts local logs including retries and collected artifacts. Nodes count job output directories once across retries, plus per-item managed project resources and shared resources.
- External path scanning is available only on local or SSH nodes. Overlapping registrations are skipped. External sizes are separate from managed totals.
- Deletion locking checks per-resource usage (command/env path references and live Linux process open files, working directories and memory maps), allowing unrelated resources in the same project to be deleted while a job is running.
- Scans never delete files. Report logical file sizes, which exclude the database and code workspaces. Hard links can skew estimates of reclaimable space.
