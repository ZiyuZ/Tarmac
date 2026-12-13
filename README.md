<p align="center"><img src="docs/assets/logo.svg" alt="" width="64" height="64" /></p>
<h1 align="center">Tarmac</h1>
<p align="center"><strong>English</strong> · <a href="README.zh-CN.md">简体中文</a></p>

Tarmac is a self-hosted job queue for developers and coding agents. Submit a command from your project directory, run it locally or on a remote worker, and follow logs and results in the browser.

Tarmac syncs project changes before remote runs, schedules jobs by dependencies and GPU availability, and can notify the submitting agent when a batch finishes. The CLI, controller, worker and dashboard ship in one binary.

![Tarmac dashboard with the job queue, training progress and live logs](docs/assets/screenshot.webp)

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

In a second terminal, submit a job and check the queue.

```sh
tarmac run -t --node local -- "echo hello-tarmac"
tarmac status -t
```

Open [the dashboard](http://127.0.0.1:7700) and select the job to see `hello-tarmac` in its logs. To run your own project remotely, add a worker under **Nodes**.

## Guides

- [Set up a worker, build from source or upgrade](docs/setup.md)
- [Submit batches and retrieve results](docs/jobs.md)
- [Report metrics from Python or over HTTP](docs/reporting.md)
- [Coding agent guide and completion callbacks](skills/tarmac/SKILL.md) · Install with `tarmac skill install`.

[MIT License](LICENSE)
