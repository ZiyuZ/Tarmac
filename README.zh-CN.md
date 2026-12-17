<p align="center"><img src="docs/assets/logo.svg" alt="" width="64" height="64" /></p>
<h1 align="center">Tarmac</h1>
<p align="center"><a href="README.md">English</a> · <strong>简体中文</strong></p>

Tarmac 是面向开发者和编程 Agent 的自托管任务队列。在项目目录提交命令，交给本机或远端 GPU 节点执行，打开浏览器即可实时查看日志、阶段进度和实验指标。

Tarmac 会在远端执行前同步项目改动，按任务依赖和可用 GPU 安排调度，支持复用节点数据集与缓存、提交自动清理的 `--ephemeral` 临时任务，并在批次结束后通知提交任务的 Agent。命令行、控制器、Worker 和网页控制台打包在同一个可执行文件里，并附带零依赖 Python SDK（`from tarmac import job`）。

![Tarmac 控制台中的任务队列、训练进度和实时日志](docs/assets/screenshot.zh-CN.webp)

| 指标与结果 | 节点与 GPU 监控 |
| :---: | :---: |
| ![实验结论、最终摘要与指标曲线](docs/assets/screenshot-metrics.zh-CN.webp) | ![集群 GPU 显存、利用率与资源趋势](docs/assets/screenshot-nodes.zh-CN.webp) |
| **资源与缓存** | **通知与回调** |
| ![项目缓存目录与已登记数据集路径](docs/assets/screenshot-resources.zh-CN.webp) | ![Agent 回调通道与发送历史记录](docs/assets/screenshot-notifications.zh-CN.webp) |

## 安装

**Linux 或 WSL2**

```sh
curl -fsSL https://raw.githubusercontent.com/ZiyuZ/Tarmac/main/install.sh | sh
```

**Windows PowerShell**

```powershell
irm https://raw.githubusercontent.com/ZiyuZ/Tarmac/main/install.ps1 | iex
```

也可以直接[下载可执行文件](https://github.com/ZiyuZ/Tarmac/releases/latest)或[从源码构建](docs/setup.zh-CN.md)。

## 运行第一个任务

在终端启动控制器。首次启动时，Tarmac 会自动创建本机节点。

```sh
tarmac server
```

保持控制器运行。另开一个终端，提交任务并查看队列。记下返回的任务 ID。

```sh
tarmac run -t --node local -- "echo hello-tarmac"
tarmac status -t
```

打开[控制台](http://127.0.0.1:7700)，选中任务，在实时日志里就能看到 `hello-tarmac`。也可以用 `tarmac logs <job_id>` 查看日志，将 `<job_id>` 换成刚才的任务 ID。

## 使用指南

[文档目录](docs/README.md) · [命令速查](docs/features.md) · [发布说明](docs/releases/README.md)

- [部署节点、源码构建与升级](docs/setup.zh-CN.md)
- [提交批次与获取结果](docs/jobs.zh-CN.md)
- [复用执行节点上的数据集和缓存](docs/resources.zh-CN.md)
- [用 Python 或 HTTP 上报进度与指标](docs/reporting.zh-CN.md)
- [排查队列与失败、重试和清理数据](docs/operations.zh-CN.md)
- [Agent 操作指南与完成回调](skills/tarmac/SKILL.md)，运行 `tarmac skill install` 安装。

[MIT 许可证](LICENSE)
