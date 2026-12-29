# 命令速查 · CLI reference

[文档目录 · Documentation](README.md) · [任务与批次](jobs.zh-CN.md) · [Jobs and batches](jobs.md)

用实际 ID 或路径替换尖括号占位符。多数查询和控制命令支持将选项放在 ID 前或后，`run` / `edit` 的任务命令放在 `--` 后。多数查询默认返回 JSON，支持 `-t` 的命令可以切换到文本。

Replace angle brackets with actual IDs or paths. Most query and control commands accept flags before or after positional IDs; put job commands after `--` on `run` and `edit`. Most queries return JSON by default. Use `-t` for text where supported.

| 操作 · Task | 命令 · Command |
| --- | --- |
| 查看帮助 · Help | `tarmac --help`, `tarmac run --help` |
| 控制器与节点 · Controller and nodes | `tarmac status -t`, `tarmac node ls -t` |
| 本机运行 · Local run | `tarmac run --node local -- "echo hello"` |
| 一次性临时任务 · Ephemeral run | `tarmac run --ephemeral -- ./check.sh` |
| 数据集和缓存 · Datasets and caches | `tarmac resource ls --node <node_id>`, `tarmac skill resources` |
| 申请一张 GPU · Request one GPU | `tarmac run -g 1 -- uv run python train.py` |
| 提交或导出批次 · Submit or export | `tarmac submit batch.yaml`, `tarmac export -f yaml <batch_id>` |
| 编辑任务或批次 · Edit job or batch | `tarmac edit -g 1 <job_id>`, `tarmac edit --batch --on-failure stop_batch <batch_id>` |
| 上报指南与 SDK · Reporting and SDK | `tarmac skill reporting`, `tarmac python --help` |
| 更新项目 SDK · Refresh project SDK | `tarmac python vendor --update <dir>` |
| 任务详情 · Job details | `tarmac show <job_id>` |
| 跟踪日志 · Follow logs | `tarmac logs -f <job_id>` |
| 排队与失败 · Diagnose | `tarmac diagnose <job_id>` |
| 执行历史 · Attempts | `tarmac logs --list-attempts <job_id>` |
| 结果与比较 · Results and comparison | `tarmac result <job_id>`, `tarmac compare <batch_id>` |
| 拉取文件 · Retrieve files | `tarmac pull -o ./out <job_id>` |
| 取消、重排、重启或重试 · Cancel, requeue, restart or retry | `tarmac cancel <job_id>`, `tarmac requeue <job_id>`, `tarmac restart <job_id>`, `tarmac retry <job_id>` |
| 节点管理 · Manage nodes | `tarmac node start\|stop\|pause\|resume\|default\|rm <node_id>` |
| 通知渠道 · Notifiers | `tarmac notifier ls -t`, `tarmac notifier test <name>`, `tarmac notifier rm <name>` |
| 磁盘空间保护 · Disk space guard | `tarmac settings --disk-guard-min-free-gb 10`, `tarmac node ls` · [节点阈值](operations.zh-CN.md#磁盘空间保护) / [Node thresholds](operations.md#disk-space-guard) |
| 控制器配置 · Controller settings | `tarmac settings`, `tarmac settings --default-max-retries 2 --report-digits 6` |
| 归档或恢复 · Archive or restore | `tarmac archive <batch_id>`, `tarmac unarchive <batch_id>` |
| 预览清理 · Preview deletion | `tarmac purge --dry-run -t <batch_id>` |

永久删除前请阅读[清理说明](operations.zh-CN.md)。Read the [retention guide](operations.md) before deleting data.
