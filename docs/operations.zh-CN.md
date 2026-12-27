# 排障与数据管理

[文档目录](README.md) · [任务与批次](jobs.zh-CN.md) · [English](operations.md)

用 `tarmac status -t` 查看节点、未归档批次的状态统计，以及正在同步、运行或收集结果的任务。用 `tarmac status -t --batch <batch_id>` 查找排队中或已结束的任务，已归档批次也可查询。加 `--all` 可列出所有未归档任务。

查询单个任务用 `tarmac status <job_id>`，结果在 `jobs[0]`。用 `tarmac show <job_id>` 查看执行详情，用 `tarmac show --batch <batch_id>` 核对批次配置。需要查看命令和环境变量时，再为 `show` 或 `history` 加上 `--full`。这些内容可能包含密钥。

## 任务一直在排队

```sh
tarmac diagnose <job_id>
tarmac node ls -t
```

查看 `queue_reasons`。自动选节点时，不同节点可能有不同原因。

| 原因 | 下一步 |
| --- | --- |
| `dependency` | 查上游任务。上游最终失败后，下游可能进入终态 `blocked`。 |
| `workspace` | 同一节点的目标目录已被占用。查看正在同步或执行的任务，即使有空闲 GPU 也要等目录释放。 |
| `no_node`、`tags` | 核对节点 ID 和全部必需标签。 |
| `disabled`、`paused`、`offline`、`upgrading` | 在「节点」查看是否已启用、暂停、断线或正在升级。 |
| `disk`、`disk_probe` | 核对磁盘保护阈值、`--min-disk` 和节点监测路径。长时间没有采样请检查 Worker 版本。 |
| `gpu_probe`、`vram_capacity` | 检查节点上的 `nvidia-smi` 和采样错误。节点在线时仍可能缺少有效的显存数据。 |
| `gpu_count`、`gpu_busy`、`external`、`vram`、`vram_limit` | 核对卡数、已分配的卡、外部显存占用和每张卡的空闲显存。 |

## 磁盘空间保护

默认开启。在「设置 → 调度与执行」调整，或运行 `tarmac settings --disk-guard=true --disk-guard-min-free-gb 10 --disk-guard-pause-batch=true`。工作区、输出盘或额外监测路径低于 **10 GiB** 时暂停向该节点派发任务，空间恢复后自动解除。单个任务的 `--min-disk` 仍独立生效。

在「节点 → 编辑 → 高级设置」中可单独设置该节点的最低可用空间，留空则继承全局值。节点阈值适用于所有监测路径，不能单独开启已全局关闭的保护。新建节点时也可用 `tarmac node add --disk-guard-min-free-gb 2` 指定。

额外监测路径逐行填写节点上已挂载的绝对目录。WSL 可填虚拟磁盘所在的 Windows 盘，如 `/mnt/e`。不自动挂载，无法读取时仅提示异常。`tarmac node ls` 返回各路径的 `disk_spaces`。直连 Worker 需手动升级。

运行时策略随派发下发。Linux Worker 每 2 秒检查磁盘和进程组写入量，低空间时累计写入达到 **16 MiB** 就强制终止该任务，标记 `failure_kind=disk_guard`，跳过自动重试，按显存保护的规则通知并默认暂停批次。检查写入源、释放空间后再手动重试及恢复批次。进程组写入量跨盘统计，无法精确归因到某块盘，普通检查点也可能触发。采样无法保证拦住瞬时写满，非 Linux 节点仅做派发检查。

## 任务显存保护

在「设置 → 调度与执行」中调整。默认开启，对后续派发的 GPU 任务生效。Worker 复用现有的显卡采样。任一分配给任务的 GPU 显存占用率持续 **30 秒** 达到或超过 **90%**，就强制终止该任务。可设置 1–100% 和 5–3600 秒。各卡独立计时，回落或采样中断会重新计时。运行期间可在任务活动栏或 `tarmac diagnose <job_id>` 查看超限时长。

按整张卡计算，其他应用和框架预分配也可能触发保护。派发前的「外部显存占用阈值」独立生效。

触发后任务以 `failure_kind=vram_guard` 失败，跳过自动重试。若批次已配置 Agent 回调，会跳过智能合并窗口或仅批次完成时通知的等待，静默策略 `none` 仍然生效。默认暂停批次，优先于 `stop_batch`，其他已运行任务继续执行，依赖失败任务的下游仍按规则阻塞。关闭「触发时暂停批次」后按批次原失败策略处理。调整训练批大小或修复显存增长后，用 `tarmac retry <job_id>` 重试，批次暂停时用 `tarmac resume <batch_id>` 恢复调度。

## 进度停住或执行失败

```sh
tarmac show <job_id>
tarmac logs --tail 40 <job_id>
tarmac logs --list-attempts <job_id>
tarmac logs --attempt 1 --tail 40 <job_id>
```

- **运行中**。对照 `diagnose` 的心跳、进程活动和日志。更换阶段名称、增加计数或将正计数归零时会更新最近推进时间。指标和消息不影响计时。已完成的阶段不提示停滞。
- **收集中**。进入 `collecting` 时进程已经退出。控制器还在收取结果，先查连接状态和退出码。
- **失败**。检查 `failure_reason` 和 `sync_summary`。退出码 137 可能与强制终止有关，判断内存耗尽还需要系统日志等证据。

取消单个任务用 `tarmac cancel <job_id>`，取消整批剩余任务用 `tarmac cancel --batch [--archive] <batch_id>`（或在批次「…」菜单选择「取消剩余任务」）。若返回 `cancelling`，用 `show` 等待终态。若需要让运行中或同步中的任务让出显卡并重新回到队列（让更高或同等优先级的排队任务先跑），可使用 `tarmac requeue <job_id>`（或在网页端点击停止按钮选择「停止并重新排队」），不会阻塞下游依赖也不会发送取消通知。若运行中或同步中的任务代码已更新，需要立即应用新代码而不重新排队，可使用 `tarmac restart <job_id>`（或网页端的「重启」按钮）：它会停止当前执行、重新同步最新工作区代码，并优先于排队任务直接启动新一次执行，同时保留执行历史且不会阻塞下游依赖任务。确认没有自动重试在排队后，可用 `tarmac retry <job_id>` 重试已结束的任务。多次执行共用输出目录，重试前先保存要保留的文件。

## 临时任务

一次性检查可用 `tarmac run --ephemeral -- ./check.sh`，也可用 `tarmac submit --ttl 2h checks.yaml` 自定义保留时间。整批任务都成功或取消后立即归档，默认 1 小时后永久清理记录、日志和输出。只要有任务失败或被阻塞，就保留整批供排查。即使全局自动清理关闭，临时策略也会生效。

悬停或点击「临时」可查看保留时间或过期时间。清理开始前，在批次配置中关闭临时策略，或运行 `tarmac edit --batch --ttl 0 <batch_id>` 即可恢复全局策略。手动取消归档也会清除临时策略。重试或追加任务会保留临时策略，等整批再次结束后重新计时。

## 归档与永久删除

`tarmac archive <batch_id>` 将已结束的批次移出活动列表，保留文件和记录。用 `tarmac unarchive <batch_id>` 恢复。归档本身不会释放任务文件占用的空间。

任何已结束的批次（无论是否归档，只要没有运行或排队中的任务且无活跃跨批依赖），都可以在批次右上角的「…」菜单或用 `tarmac purge <batch_id>` 直接发起预览与永久删除确认。

1. 先将要保留的结果复制到任务目录以外。用 `tarmac purge --dry-run -t <batch_id>` 核对批次和已知文件大小。节点离线时估算可能不全。
2. 确认要永久删除后，运行 `tarmac purge <batch_id>`，在终端输入 `yes`。可列出多个 ID。`--archived` 会选择执行时的全部归档批次。
3. 逐批查看状态。`blocked` 表示未能开始，`pending` 表示会继续清理，部分文件可能已经删除。只有 `deleted` 表示日志、产物、任务输出及数据库记录均已删除。项目和共享工作区保留。

节点换机或更换数据目录后，需要接回原存储才能核实清理结果。仅复用节点名无法证明旧文件已删除。

在**设置 → 数据、产物与保留**和**危险操作**中（或通过 `tarmac settings --auto-archive-hours` / `--auto-purge-days`）可分别配置自动归档和自动删除。自动删除默认关闭，可选归档后 7、30 或 90 天。启用后，已到期的批次可能立即删除。如果批次仍有待发通知，系统会推迟自动删除，并在开始清理前重新核对保留期限。关闭策略后，已进入清理流程的批次仍会继续处理。查看托管空间占用可前往**资源 → 存储占用**。
