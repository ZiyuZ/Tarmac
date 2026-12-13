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
