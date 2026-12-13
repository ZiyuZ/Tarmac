# 命令速查 · CLI reference

[文档目录 · Documentation](README.md) · [任务与批次](jobs.zh-CN.md) · [Jobs and batches](jobs.md)

用实际 ID 或路径替换尖括号占位符。选项放在 ID 前，`run` 的任务命令放在 `--` 后。多数查询默认返回 JSON，支持 `-t` 的命令可以切换到文本。

Replace angle brackets with actual IDs or paths. Put flags before IDs and the job command after `--`. Most queries return JSON by default. Use `-t` for text where supported.

| 操作 · Task | 命令 · Command |
| --- | --- |
| 查看帮助 · Help | `tarmac --help`, `tarmac run --help` |
| 控制器与节点 · Controller and nodes | `tarmac status -t`, `tarmac node ls -t` |
| 本机运行 · Local run | `tarmac run --node local -- "echo hello"` |
| 数据集和缓存 · Datasets and caches | `tarmac resource ls --node <node_id>`, `tarmac skill resources` |
| 申请一张 GPU · Request one GPU | `tarmac run -g 1 -- uv run python train.py` |
| 提交或导出批次 · Submit or export | `tarmac submit batch.yaml`, `tarmac export -f yaml <batch_id>` |
| 上报指南与 SDK · Reporting and SDK | `tarmac skill reporting`, `tarmac python --help` |
| 更新项目 SDK · Refresh project SDK | `tarmac python vendor --update <dir>` |
| 任务详情 · Job details | `tarmac show <job_id>` |
| 跟踪日志 · Follow logs | `tarmac logs -f <job_id>` |
| 排队与失败 · Diagnose | `tarmac diagnose <job_id>` |
| 执行历史 · Attempts | `tarmac logs --list-attempts <job_id>` |
| 结果与比较 · Results and comparison | `tarmac result <job_id>`, `tarmac compare <batch_id>` |
| 拉取文件 · Retrieve files | `tarmac pull -o ./out <job_id>` |
| 取消或重试 · Cancel or retry | `tarmac cancel <job_id>`, `tarmac retry <job_id>` |
| 暂停或恢复派发 · Pause or resume dispatch | `tarmac node pause <node_id>`, `tarmac node resume <node_id>` |
| 归档或恢复 · Archive or restore | `tarmac archive <batch_id>`, `tarmac unarchive <batch_id>` |
| 预览清理 · Preview deletion | `tarmac purge --dry-run -t <batch_id>` |

永久删除前请阅读[清理说明](operations.zh-CN.md)。Read the [retention guide](operations.md) before deleting data.
