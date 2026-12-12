# Tarmac 设计文档

> **Tarmac**（机场停机坪）：一款用 **Go** 编写的、单二进制、零容器、彻底语言无关的自托管 GPU 任务队列与跨机调度工具。  
> 本地改完代码后，任务在停机坪完成同步与整备，排队滑行至本机或远端 GPU 跑道起飞，跑完自动带回轻量产物并通知人或 AI Agent。

## 文档导航

| 文档 | 说明 |
| --- | --- |
| [架构与核心设计](architecture.md) | 拓扑角色、SSH 托管与断连恢复、派发前同步、数据模型、通知聚合、产物约定与 Web UI 选型 |
| [功能清单与路线图](features.md) | P0 / P1 / P2 完整功能清单、CLI 命令形态与 API 概览 |

## 核心设计原则

1. **单二进制、零容器、免环境配置**：Go 静态编译（`CGO_ENABLED=0`，覆盖 `linux/amd64` 与 `linux/arm64`），内置纯 Go SQLite 与 `embed.FS` Web UI。
2. **全托管 Worker（SSH-First）**：节点配置在 Web UI 完成；点击启动后由 Controller 通过 SSH 自动分发二进制、自动生成 Token 并拉起后台 Worker。
3. **语言无关**。所有任务均为普通 Shell 子进程（`Setpgid` 进程组隔离），沿用项目自己的 `uv`、`conda` 或 `cargo` 环境。Python 任务可选用 [Worker 内置的上报模块](../README.zh-CN.md#进度与指标上报)。
4. **SQLite 为唯一事实来源**：批次（Batch）、任务（Job）、依赖、节点与通知预设均存 SQLite，告别手改 YAML；支持纯 CLI 创建与向已有批次追加任务。
5. **Agent-First（CLI + Skill + 可插拔通知）**：不做重型 MCP，聚焦 `--json` 输出的 CLI、标准 `SKILL.md` 和支持防刷屏聚合的可插拔通知渠道（Codex / Paseo / AGY / Webhook）。
