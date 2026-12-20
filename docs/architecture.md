# Tarmac 架构与代码导航

[文档目录](README.md) · [部署与升级](setup.zh-CN.md) · [排障与数据管理](operations.zh-CN.md)

Tarmac 把 CLI、控制器、Worker 和网页控制台打包在一个可执行文件中。理解一次任务执行，先区分三处状态。控制器保存调度记录，Worker 管理实际进程和文件，客户端发出请求并读取结果。

```text
CLI / 浏览器 ── HTTP ──▶ 控制器 ── SQLite
                         ├── 本机 Worker ──▶ 任务进程
                         ├── SSH 隧道 ──▶ 远端 Worker ──▶ 任务进程
                         ├── HTTP ──▶ 直连 Worker ──▶ 任务进程
                         └── 命令 / Webhook ──▶ 通知接收方
```

## 1. 从命令到批次

[CLI](../internal/cli/submit.go) 将 `run` 或 `submit` 转换为控制器请求。[控制器 API](../internal/controller/api_jobs.go) 解析工作目录、批次策略和依赖，[存储层](../internal/store/submit.go) 将批次、任务及依赖写入 SQLite。批量提交整体成功或失败。请求超时后，客户端仍需查询服务端是否已经提交。

| 标识 | 生命周期 | 用途 |
| --- | --- | --- |
| `batch_id` | 同一批次可追加任务 | 共享失败策略、通知路由和归档状态 |
| 任务 ID | 重试时保留，任务名在批内唯一 | 依赖关系、排队和结果查询 |
| `execution_id` | 每次执行单独分配 | 重连对账、日志和指标归属 |

典型路径为 `queued → syncing → running → collecting → succeeded`。依赖未满足时任务留在队列，最终失败的上游可能使下游进入 `blocked`。其余终态为 `failed` 和 `cancelled`。状态定义见[数据模型](../internal/model/model.go)。

## 2. 选节点与同步

[调度器](../internal/controller/scheduler.go) 检查依赖、节点标签、连接与暂停状态、工作区、磁盘和 GPU。调度以节点和目标目录的组合预留工作区。即使有空闲显卡，另一个需要同一目录的任务也可能排队。

- **本机**使用源目录，跳过文件传输。运行中对源文件的修改可能影响任务。
- **远端**使用节点工作根目录下的项目目录。[同步器](../internal/syncer/syncer.go) 在派发时读取控制器可见的源文件，应用根目录忽略规则，生成清单。Worker [计算差异并应用增量归档](../internal/worker/sync.go)。排队期间修改的文件可能进入此次执行。Git 仅记录提交号和工作区是否有未提交改动。
- **GPU** 由 Worker [异步采样](../internal/worker/gpu_cache.go)。控制器依据采样、已预留的卡、外部显存占用阈值和任务的单卡最低空闲显存选卡。采样异常时 CPU 任务仍可执行。

[派发](../internal/controller/dispatch.go)在同步后重新核对任务、批次暂停状态和 GPU，再将带有 `execution_id` 的 `queued` 记录写入数据库并向 Worker 发送请求。调度器只派发没有执行 ID 的排队任务。若 Worker 已接受任务而控制器未能写入 `running`，下一次成功获取运行状态时可以按执行 ID 补写，期间仍保留 GPU 和工作区。

## 3. 连接、执行与重连

[传输层](../internal/transport/manager.go) 管理本机独立进程、SSH 部署与端口转发，以及对独立 Worker 的连接。控制器记住需要重连的节点。暂停只影响新派发，显式停止会关闭自动重连。

[Worker](../internal/worker/execution.go) 启动任务进程、记录日志并保存执行状态。隧道断开后，仍存活的 Worker 可以继续执行。[控制器连接管理](../internal/controller/connections.go) 恢复连接后，控制器[根据执行 ID 对账](../internal/controller/reconcile.go)。失去连接本身不足以判断任务失败，直接重提可能重复执行。

连接兼容性由协议号决定。托管 Worker 需要更新且协议一致时，控制器先停止新派发，等已有工作结束并收齐结果。协议缺失或不匹配时会立即重启托管 Worker。直连 Worker 由所在主机维护。详见[升级指南](setup.zh-CN.md)。

## 4. 日志、指标与文件

任务进程通过标准输出和标准错误写日志，通过 Worker 提供的 `TARMAC_REPORT_URL` 上报进度、配置、指标与结论。[Python SDK](../python/) 和 HTTP 使用同一套[上报协议](../skills/tarmac/references/reporting.md)。控制器按执行区分数据，重试后可查以前的日志。

[Worker 上报处理](../internal/worker/report.go)校验报告并写入执行日志。[控制器](../internal/controller/progress.go)按执行记录顺序处理 `stage` 和 `current`，根据可选的 `total` 计算阶段百分比。变更阶段名称或将正计数归零时，`stage_index` 递增，重新计算速度和阶段剩余时间。进度不会改变任务执行状态。阶段名按原文显示，指标按独立的 `phase` 分组。只有显式上报的 `message` 进入状态消息历史。曲线使用指标的数值坐标，上报阶段进度不会生成新的观测点。

[结果查询](../internal/controller/results.go) 区分每个指标的最新值、独立最优值和指定目标下的整组观测。网页和 CLI 可以展示同一批次的多次实验。前端由 [web](../web/) 构建到 `web/dist`，随 Go 二进制分发。

文件与指标的生命周期不同。任务重试可能复用旧输出目录，`TARMAC_OUTPUT_DIR` 中的文件可能来自上一次执行。轻量交付文件放在 `TARMAC_ARTIFACTS_DIR`。进入 `collecting` 表示进程已经退出，控制器仍需收齐结果。指标读取或写入失败时，控制器等下一轮轮询重试。[最终日志归档](../internal/controller/collection.go)只在读到文件末尾且写入成功后替换本地文件。归档失败会记录错误，仍可确认执行完成。

[网页控制台](../web/src/hooks/useDashboard.ts)按区刷新数据。刷新期间收到的 SSE 事件会在最新快照上[按顺序重放](../web/src/dashboard.ts)。进度事件只更新执行 ID 匹配的任务，避免重试后显示上一次的进度。

[资源](resources.zh-CN.md)由节点独立保存，控制器记录已登记的外部路径。每次执行时，任务通过 `TARMAC_RESOURCES` 获得当前项目和节点共享区的顶层资源名与绝对路径。同名时项目资源优先，同一范围内重名会报错。清理任务输出和重置工作区不会清理托管资源。登记不会改变原文件的保留规则。

## 5. 通知与保留

SQLite [表结构](../internal/store/schema.go)与[迁移逻辑](../internal/store/migrations.go)分别维护。更新任务时，运行状态与配置使用独立写入路径。[执行历史](../internal/store/attempts.go)与重试后的下一状态在同一事务中保存。

[通知引擎](../internal/notify/) 根据批次的触发策略，通过控制器上的命令或 Webhook 向指定目标投递。渠道可以复用，目标跟随批次。投递记录只说明发送结果。详见[会话回调](../skills/tarmac/references/callbacks.md)。

[归档](../internal/controller/archive.go) 保留记录和文件。[永久清理](../internal/controller/purge.go) 需要 [Worker 核实存储并删除任务文件](../internal/worker/purge.go)。控制器最后删除数据库记录。部分清理后仍可能处于 `pending`，因此恢复原节点存储是完成清理的重要条件。
