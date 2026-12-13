# Tarmac 文档 · Documentation

第一次使用？从[安装到第一条日志](../README.zh-CN.md)只需两个终端和本机节点。

New to Tarmac? [Run a local job](../README.md) in two terminals. No GPU or remote host required.

| 你想做什么？ | What do you want to do? |
| --- | --- |
| [接入 SSH 或直连节点、安装服务、构建与升级](setup.zh-CN.md) | [Connect workers, install services, build or upgrade](setup.md) |
| [同步代码、申请 GPU、提交批次、比较结果](jobs.zh-CN.md) | [Sync code, request GPUs, submit batches and compare runs](jobs.md) |
| [复用数据集和缓存](resources.zh-CN.md) | [Reuse datasets and caches](resources.md) |
| [上报进度、指标、结论和文件](reporting.zh-CN.md) | [Report progress, metrics, conclusions and files](reporting.md) |
| [排查队列、失败和重试，管理归档与删除](operations.zh-CN.md) | [Diagnose waits and failures, retry, archive or purge](operations.md) |
| [按任务查命令](features.md) | [Find a command by task](features.md) |

## 编程 Agent · Coding agents

运行 `tarmac skill` 查看概览，或用 `tarmac skill install` 安装到 `~/.agents/skills/tarmac/`。需要会话回调时，先确认控制器上存在可用渠道，再为批次指定接收者。

Read the [agent guide](../skills/tarmac/SKILL.md) with `tarmac skill` or install it with `tarmac skill install`. For completion callbacks, verify the controller channel and select the recipient before submitting.

| `tarmac skill <topic>` | 参考资料 · Reference |
| --- | --- |
| `submit` | [提交参数与批次字段 · Submission flags and batch schema](../skills/tarmac/references/submit.md) |
| `resources` | [项目资源与节点共享 · Project and shared resources](../skills/tarmac/references/resources.md) |
| `callbacks` | [会话路由与投递记录 · Routing and receipts](../skills/tarmac/references/callbacks.md) |
| `results` | [指标判优与执行历史 · Ranking and attempts](../skills/tarmac/references/results.md) |
| `reporting` | [Python SDK、结构化日志与 HTTP · SDK, logs and HTTP](../skills/tarmac/references/reporting.md) |
| `operations` | [节点、策略与清理 · Nodes, policies and cleanup](../skills/tarmac/references/operations.md) |

## 项目资料 · Project

- [架构与代码导航 · Architecture (中文)](architecture.md)
- [版本索引与升级提示 · Release notes](releases/README.md)
