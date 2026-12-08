# Tarmac

> **单二进制、零容器、彻底语言无关的自托管 GPU 任务队列与跨机调度工具。**

*Tarmac*（机场停机坪）专为「本地开发机（人工或 AI Agent 改代码）+ 本机/远端 Linux/WSL2 GPU 节点」的科研与实验工作流设计：本地改完代码后，任务在停机坪完成增量同步与整备，排队滑行至目标 GPU 跑道起飞，跑完自动带回轻量产物并通知人或 Coding Agent。

> **状态**：设计已完成，正在推进 P0 MVP 开发。详细设计见 [docs/README.md](docs/README.md)。

## 核心特性

* **单二进制、零环境依赖**：Go 静态编译（`CGO_ENABLED=0`），内置纯 Go SQLite 与 `embed.FS` 现代 Web UI，无需 Docker、数据库或外部运行环境。
* **全托管 Worker（SSH-First）**：在 Web UI 配置节点后一键启动，Controller 自动通过 SSH 分发静态二进制、生成 Token 并以独立会话拉起远端 Worker；隧道支持 Keepalive 自动重连与断连保活。
* **彻底语言无关**：`uv run ...`、`python ...`、`cargo run ...`、`bash ...` 均作为普通 Shell 子进程组（`Setpgid`）执行，不接管用户环境，取消/超时自动回收整棵进程树。
* **派发前增量同步（Sync-on-Dispatch）**：内置纯 Go 清单比对与增量传输（**零外部 `rsync` 依赖**），仅在目标节点对应项目空闲、即将派发新任务时同步改动文件，并自动记录 Git Commit / Diff 快照便于复现。
* **批次、轻量依赖与防刷屏通知**：SQLite 为唯一事实来源，支持纯 CLI 创建与追加批次、轻量 DAG 依赖（`--after`）、`smart` 失败防抖合并通知与可插拔通知渠道（Codex / Paseo / AGY / Webhook）。
* **零侵入指标与学术风 Web UI**：通过环境变量 `TARMAC_REPORT_URL` 零依赖上报进度与训练指标，内置浅色/深色双主题 Web UI 与基于 **Observable Plot** 的现代学术风指标曲线。

## 文档

* [设计文档索引](docs/README.md)
* [架构与核心设计](docs/architecture.md)
* [功能清单与路线图](docs/features.md)
