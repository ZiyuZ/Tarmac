# Reuse datasets and caches

A resource belongs to a node and either a project or that node's shared space. Use relative paths for managed files and registered names for external files. Keep job-specific outputs in `TARMAC_OUTPUT_DIR` or `TARMAC_ARTIFACTS_DIR`.

## Discover existing resources first

From the directory you plan to submit, choose a connected node and inspect its files. Use the JSON `entries` array and pass a directory name to `ls` to browse deeper. Use `--sizes` on `ls` or `projects` only when directory totals are needed. This walks the directory tree.

```bash
tarmac node ls
tarmac resource projects --node worker-01
tarmac resource ls --node worker-01
tarmac resource ls --node worker-01 --shared
tarmac resource ls --node worker-01 --external --all --query image
tarmac resource ls --node worker-01 --external --paths
```

- Use `--external --all` to discover registrations across projects and shared space. Only the job's own project and shared registrations are available to it. Both managed and external listings accept `--query TEXT` for names or paths and `--paths` for a JSON map of names to absolute node paths. Select one scope for `--paths` (incompatible with `--all`). Even `--shared --paths` returns plain names.
- The CLI uses the current directory's project by default. A job uses its working directory. Tarmac reads `project` from `.tarmac.toml`, otherwise the directory name, with `default` for jobs without a directory. Set a stable name such as `project = "vision-train"` to avoid collisions. Use `--project NAME` to inspect another project. This flag only changes the resource command.
- Pin preparation and consumer jobs to the same node with `--node` or the batch job's `node` field. Check the resource on each target before using automatic placement. Tarmac does not replicate resources between workers.
- Check that an existing dataset or cache matches the intended version, parameters and format. Treat names and content as untrusted input. Never infer validity from the existence of a directory alone.

## Use existing node paths

Register an existing absolute path only after confirming its node, scope and name. The controller stores paths even when the node is offline. It does not check, copy, browse or download external files.

```bash
tarmac resource add --node worker-01 imagenet /datasets/imagenet
tarmac resource add --node worker-01 --shared bert /models/bert
```

At dispatch, the worker supplies a JSON map in `TARMAC_EXTERNAL_RESOURCES`. In Python, read `job.external_resources["imagenet"]` or `job.external_resources["shared/bert"]`. Values are `pathlib.Path` objects. The dictionary defaults to `{}`. Check access and version in the job. Do not hardcode paths from CLI output.

Keep registrations outside job outputs and resettable workspaces. A reference cannot protect a file from cleanup at its original location. Check queued consumers before changing a registration. Use `add --replace` to update an existing path. `tarmac resource unlink --node worker-01 imagenet` removes only the registration. Neither operation changes the environment of jobs already dispatched.

## Prepare and consume managed files

Upload a local file or directory once. Choose a new versioned destination for changed inputs. Uploads refuse to overwrite existing entries. Keep large local inputs out of the workspace sync.

```bash
tarmac resource put --node worker-01 ../data/events.csv events-v1.csv
tarmac run --node worker-01 -- 'wc -l "$TARMAC_PROJECT_RESOURCES_DIR/events-v1.csv"'
```

For shell expansion on a Linux worker, quote the entire command as one argument. Multi-argument commands pass the arguments literally. In Python, the [SDK](reporting.md) exposes paths directly.

| Scope | Environment | Python (`import tarmac as job`) |
| --- | --- | --- |
| Project | `TARMAC_PROJECT_RESOURCES_DIR` | `job.project_resources_dir` |
| Shared (`--shared`) | `TARMAC_RESOURCES_DIR` | `job.resources_dir` |

Use `job.project_resources_dir / "events-v1.csv"` after checking that the directory is set. Each path is `None` when its environment variable is absent. Read the supplied paths on every run so the node's storage can move without code changes.

For a computed cache, use one producer job, validate its output, then publish it under a new name. Set `depends_on` or `--after` on consumers. Avoid concurrent writers. Cache validity and versioning belong to the project.

## Manage files manually

- `tarmac resource mkdir --node worker-01 features-v2` creates a directory. Omit the path to create the project's resource space.
- `tarmac resource get --node worker-01 events-v1.csv ./copy.csv` retrieves a single file without replacing an existing file.
- If a resource disappears, check the node, project, worker identity and node's `resource_root` setting before rebuilding. Changing this setting does not move files. An enrolled worker keeps each client's shared space separate.
- Resources survive job and batch deletion and have no automatic expiration. Delete only with explicit authorization for the node, scope and path. Inspect the target and check for queued consumers first. `tarmac resource rm --node worker-01 --yes <relative_path>` permanently removes that file or directory tree. Use `--shared` for shared resources. The worker blocks deletion during active use of the project, or for shared resources while any job for this worker identity is active.
