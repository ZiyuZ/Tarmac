<p align="center"><img src="docs/assets/logo.svg" alt="" width="64" height="64" /></p>
<h1 align="center">Tarmac</h1>
<p align="center"><strong>English</strong> · <a href="README.zh-CN.md">简体中文</a></p>

Tarmac is a self-hosted GPU job queue for individual developers and coding agents managing local workstations and SSH servers. Instead of running experiments manually in `tmux` or maintaining a full cluster scheduler like Slurm, you submit commands from your local project directory; Tarmac syncs code changes, schedules jobs onto available GPUs, streams logs and metrics to a web dashboard, and sends completion callbacks when runs finish.

![Tarmac dashboard with the job queue, training progress and live logs](docs/assets/screenshot.webp)

| Metrics & results | Nodes & GPUs |
| :---: | :---: |
| ![Experiment summary and metric curves](docs/assets/screenshot-metrics.webp) | ![Cluster GPU telemetry and usage history](docs/assets/screenshot-nodes.webp) |
| **Resources & caches** | **Notifications & callbacks** |
| ![Managed project caches and registered dataset paths](docs/assets/screenshot-resources.webp) | ![Agent callback channels and delivery history](docs/assets/screenshot-notifications.webp) |

## Features

- **Single binary, SSH setup**: The CLI, controller, worker, and web dashboard ship in one executable. Remote Linux GPU hosts connect over standard SSH without Kubernetes or Slurm.
- **Coding agent integration**: Jobs submit asynchronously with structured JSON output, and completion callbacks notify the submitting agent or webhook once a batch finishes.
- **GPU-aware scheduling**: Inspects live VRAM usage and external GPU processes before dispatch, enforces job dependencies, and prevents concurrent runs from conflicting in the same workspace.
- **[Disk space protection](docs/operations.md#disk-space-guard)** blocks dispatch on low space and can stop Linux jobs that keep writing. Set a minimum per node and monitor additional volumes, including WSL2 host drives.
- **Incremental sync and local datasets**: Transfers only changed project files before remote execution while referencing large datasets and caches stored on each node.
- **Integrated logs and metrics**: Provides live structured logs, stage progress, multi-phase metric curves, and side-by-side batch comparison in the dashboard.

## Install

**Linux or WSL2**

```sh
curl -fsSL https://raw.githubusercontent.com/ZiyuZ/Tarmac/main/install.sh | sh
```

**Windows PowerShell**

```powershell
irm https://raw.githubusercontent.com/ZiyuZ/Tarmac/main/install.ps1 | iex
```

You can also [download a binary](https://github.com/ZiyuZ/Tarmac/releases/latest) or [build from source](docs/setup.md).

## Run your first job

Start the controller in a terminal. It creates a local worker on first launch.

```sh
tarmac server
```

Leave the controller running. In a second terminal, submit a job, note its ID and check the queue.

```sh
tarmac run -t --node local -- "echo hello-tarmac"
tarmac status -t
```

Open [the dashboard](http://127.0.0.1:7700) and select the job to see `hello-tarmac` in its logs. You can also run `tarmac logs <job_id>` with the ID returned above.

## Guides

[Documentation](docs/README.md) · [CLI reference](docs/features.md) · [Release notes](docs/releases/README.md)

- [Set up a worker, build from source or upgrade](docs/setup.md)
- [Submit batches and retrieve results](docs/jobs.md)
- [Reuse datasets and caches on execution nodes](docs/resources.md)
- [Report progress and metrics from Python or HTTP](docs/reporting.md)
- [Troubleshoot jobs, retry and manage retention](docs/operations.md)
- [Coding agent guide and completion callbacks](skills/tarmac/SKILL.md) · Install with `tarmac skill install`.

[MIT License](LICENSE)
