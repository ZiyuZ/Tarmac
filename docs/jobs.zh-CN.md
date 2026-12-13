# 任务与批次

[快速开始](../README.zh-CN.md) · [English](jobs.md)

## 在远端执行命令

在项目目录查看可用的[执行节点](setup.zh-CN.md)，选定节点后提交任务。下面假设 `worker-01` 有可用的 GPU，且已经安装 uv。

```sh
tarmac node ls -t
tarmac run -t --node worker-01 -g 1 -- uv run python train.py
```

控制器会在派发前同步项目改动。CPU 任务可以省略 `-g 1`。用提交时返回的任务 ID 执行 `tarmac logs -f <job_id>` 查看实时日志。如果任务一直在排队，用 `tarmac diagnose <job_id>` 查看等待原因。

## 提交有依赖关系的任务

将以下内容保存为 `batch.yaml`。第一个任务成功后，第二个任务才会运行。

```yaml
batch_id: smoke-test
jobs:
  - name: prepare
    node: local
    command: ["echo preparing"]
  - name: verify
    node: local
    command: ["echo verified"]
    depends_on: [prepare]
```

```sh
tarmac submit batch.yaml
tarmac show -t smoke-test
tarmac result smoke-test
```

要在远端运行项目，请将顶层的 `project_dir` 设为项目在控制器上的绝对路径，并替换示例中的命令和节点。如果需要在批次完成后唤醒 Agent，请先[配置回调](../skills/tarmac/SKILL.md#notify-the-requesting-agent-on-completion)，再将上面的提交命令换成 `tarmac submit --notify-self batch.yaml`。

## 查看结果

`tarmac result <job_id>` 返回本次执行的指标、结论和产物。对于[上报了指标](reporting.zh-CN.md)的任务，可以用 `tarmac compare --objective val/loss --goal min <batch_id>` 对比同批实验。

重试后，先用 `tarmac logs --list-attempts <job_id>` 查看执行历史，再用 `tarmac logs --attempt 1 --tail 40 <job_id>` 查看第一次执行的最后 40 行日志。运行 `tarmac pull -o ./out <job_id>` 拉取文件。多次执行会共用输出目录，请确认文件来自哪次执行。

## 释放磁盘空间

用 `tarmac archive <batch_id>` 归档已结束的批次。归档保留数据，可用 `tarmac unarchive <batch_id>` 恢复。

要永久删除，先用 `tarmac purge --dry-run -t <batch_id>` 查看已知文件大小，再运行 `tarmac purge <batch_id>` 并输入 `yes` 确认。可以一次指定多个批次 ID，或用 `--archived` 选择全部已归档批次。

Tarmac 清理日志、产物和任务输出目录，保留项目文件和共享工作区。节点离线时，批次会保持待清理状态，部分文件可能已经删除。所有文件清理成功后，控制器才会删除数据库记录。

永久删除会移除空的任务目录和清空后的批次目录。节点换机或更换数据目录后，请接回原存储再清理。缺少执行历史或无法核实输出位置时，Tarmac 会保留数据库记录。

自动删除默认关闭。升级前已归档的批次从升级当天开始计时。可在设置中选择归档后 7、30 或 90 天自动删除。关闭后，已进入待清理状态的批次仍会继续清理。
