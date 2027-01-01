# 发布说明 · Release notes

[文档目录 · Documentation](../README.md) · [升级指南](../setup.zh-CN.md) · [Upgrade guide](../setup.md)

下列说明对应各自版本。跨版本升级时，请检查经过的版本是否有数据库迁移、Worker 重启或 SDK 变更。

These notes describe each release at the time it shipped. Check intervening releases for migrations, worker restarts and SDK changes.

| 版本 · Version | 重点 · Highlights |
| --- | --- |
| [v0.17.2](v0.17.2.md) | Kettu 桌面会话回调与自动识别 · Kettu desktop callbacks and session discovery |
| [v0.17.1](v0.17.1.md) | 任务与批次指标搜索、宽屏设置布局和中英文界面精简 · Metric search, balanced settings columns and shorter dashboard labels |
| [v0.17.0](v0.17.0.md) | 默认开启磁盘保护、节点独立阈值、额外监测路径和数据库 v23 · Disk space guard, per-node thresholds, additional monitored paths and schema v23 |
| [v0.16.1](v0.16.1.md) | 避免重复派发，修复过期批次编辑、自动清理、回调投递、断流下载和 SDK 子进程上报 · Dispatch recovery, batch edit conflicts, retention, notification delivery, atomic downloads and SDK fork fixes |
| [v0.16.0](v0.16.0.md) | 默认开启显存保护、控制器统一排队、Worker 协议 4、数据库 v21 和 SSH 密钥认证 · Default VRAM guard, controller queue, worker protocol 4, schema v21 and key-based SSH |
| [v0.15.0](v0.15.0.md) | 并发调度与节点删除保护、归档分页、操作组件统一和结构化失败原因 · Concurrent node scheduling, guarded deletion, paged archives, shared job actions and structured failure reporting |
| [v0.14.1](v0.14.1.md) | 写限制拦截失败原因在前端列表/详情、诊断与通知回调中显式展示 · Surface write-restriction failure reasons in Web UI, diagnostics, and notifications |
| [v0.14.0](v0.14.0.md) | 可选 Linux Landlock 任务写限制（仅允许写入输出、临时与托管资源目录）及隐式临时文件与运行时缓存环境变量收口 · Optional Linux Landlock job write restriction (output, temp, and managed resources only) and automatic temp/runtime cache env isolation |
| [v0.13.4](v0.13.4.md) | 单任务立即重启（同步最新代码）、停止并重新排队（避让同/高优先级）、Worker 重启后自动恢复任务文件与日志、窄屏任务行防遮挡与操作收纳菜单 · Immediate job restart with fresh code sync, stop-and-requeue (yield), worker output/log recovery across restarts, and narrow-screen job row layout and actions menu |
| [v0.13.3](v0.13.3.md) | 控制器调度与日志归档可靠性修复、前端行级并发操作与 SSE 处理加固、后端与前端核心模块拆分及清理 · Controller dispatch and log archival fixes, per-row UI action tracking and SSE hardening, and Go/web modularization and cleanup |
| [v0.13.2](v0.13.2.md) | 持久化存储快照与首次自动扫描、项目资源逐项统计、WizTree 风格空间分布树图与资源/产物分栏、资源级删除占用锁 · Persisted storage snapshots with first-visit auto-scan, per-item project resource sizing, WizTree-style treemap, separated outputs/resources panel, and per-resource deletion locking |
| [v0.13.1](v0.13.1.md) | 批次优先级与负数输入支持、整批取消剩余任务（可选归档）、已结束批次直接删除、构建版本号自动回填与前后端审查重构 · Batch priority & negative input, batch cancel with optional archive, direct purge of finished batches, build-info version resolution, and cleanup |
| [v0.13.0](v0.13.0.md) | Python SDK 拆分为 `runtime`/`resources`/`job`、补齐运行时环境变量与自动清理临时目录、上游依赖输出传递、`resource promote`、CLI 宿主机路径拦截与阶段倒计时 · Split SDK (`runtime`/`resources`/`job`), expanded worker env & auto-cleaned `TARMAC_TMPDIR`, upstream `TARMAC_DEPS`, `resource promote`, CLI host-path check and live stage ETA |
| [v0.12.2](v0.12.2.md) | 按竞争节点计算等待序号、等待任务显示指派节点、双语 README 与模块截图更新 · Node-aware queue ranks, inline target node display, refreshed README and module screenshots |
| [v0.12.1](v0.12.1.md) | Python SDK 改为 `from tarmac import job` 命名空间，补充上报绑定说明 · Clean `from tarmac import job` SDK namespace and reporting doc clarification |
| [v0.12.0](v0.12.0.md) | 独立阶段进度、临时任务自动清理、界面信息架构重整、SDK 生产加固与 CLI 补齐 · Stage progress, ephemeral batches, UI IA overhaul, hardened SDK and CLI parity |
| [v0.11.2](v0.11.2.md) | 精简 CLI JSON 输出、状态快照接口 · Compact CLI receipts and status snapshot |
| [v0.11.1](v0.11.1.md) | 批次原地编辑、归档清理细节优化 · In-place batch edits and archive cleanup |
| [v0.11.0](v0.11.0.md) | 通知过期与重试合并、精度配置、统一任务提交与编辑 · Notification TTL/digest, report precision and unified job edits |
| [v0.10.0](v0.10.0.md) | 任务编辑与重试、Orca 回调、批次通知转交 · Job edits, retries, Orca callbacks and batch handoffs |
| [v0.9.0](v0.9.0.md) | 按名称查询资源、存储用量 · Resource lookup by name and storage usage |
| [v0.8.0](v0.8.0.md) | 资源管理、队列排序和批次暂停 · Resources, queue ordering and batch pause |
| [v0.7.1](v0.7.1.md) | 进度标签、独立消息、SDK 接口变更 · Progress labels, messages and breaking SDK changes |
| [v0.7.0](v0.7.0.md) | Worker 协议、永久清理、单文件 SDK · Worker protocol, purge and vendored SDK |
| [v0.6.1](v0.6.1.md) | 配色与对比表 · Themes and comparison tables |
| [v0.6.0](v0.6.0.md) | 重试日志与进度 · Attempt logs and progress |
| [v0.5.0](v0.5.0.md) | 自动归档与共享设置 · Auto-archive and shared preferences |
| [v0.4.0](v0.4.0.md) | 结果对比与诊断 · Comparisons and diagnostics |
| [v0.3.1](v0.3.1.md) | 节点历史与回调 · Node history and callbacks |
| [v0.3.0](v0.3.0.md) | 指标与批量提交 · Metrics and batch submission |
| [v0.2.0](v0.2.0.md) | GPU 调度与 Python 上报 · GPU scheduling and Python reporting |
