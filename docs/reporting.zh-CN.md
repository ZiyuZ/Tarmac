# 任务上报

[文档目录](README.md) · [任务与批次](jobs.zh-CN.md) · [English](reporting.md)

Tarmac 自动收集标准输出和错误日志。要用 Python 上报进度和指标，可运行 `tarmac python --help` 查看 SDK 的函数签名和示例。

## 在项目中使用 SDK

用 `tarmac python vendor <dir>` 在指定源码目录生成 `tarmac.py`。试用时，在空目录中运行 `tarmac python vendor .`，再将以下示例保存为同目录下的 `train.py`。

```python
from tarmac import job

job.message("Training started")
for epoch in range(1, 11):
    for phase, scale in (("train", 1.0), ("val", 1.2)):
        stage = f"Epoch {epoch}/10" if phase == "train" else "Validation"
        losses = [scale / epoch for _ in job.track(range(4), stage=stage)]
        job.metrics({"epoch": epoch, "loss": sum(losses) / len(losses)}, phase=phase)

job.artifact("score.txt").write_text("0.12", encoding="utf-8")
job.result({"best_epoch": 10}, conclusion="Validation loss reached 0.12.")
```

示例需要 Python 3.9+ 和 uv。先直接运行脚本，再通过本机节点提交同一条命令。直接运行时不会上报，日志和本地产物仍然可用。改用远端节点时，请确保节点也装有 uv 和 Python，并同步 `tarmac.py` 和 `train.py`。

```sh
uv run python train.py
tarmac run --node local -- uv run python train.py
```

任务完成后，用返回的 ID 检查上报和文件。

```sh
tarmac result <job_id>
tarmac pull -o ./out <job_id>
```

结果应包含验证损失 `0.12` 和文字结论，文件位于 `out/score.txt`。`job.artifact()` 在 `TARMAC_ARTIFACTS_DIR` 下生成路径，适合小文件。大文件（如 checkpoint）可通过 `job.output("checkpoint.pt")` 写入 `job.output_dir`（`TARMAC_OUTPUT_DIR`），再用 `tarmac pull -o ./out <job_id> checkpoint.pt` 按路径下载。

按名称读取[数据集和缓存](resources.zh-CN.md)请使用 `from tarmac import resources`，调用 `resources.path("imagenet")`（或 `resources["imagenet"]`），返回执行节点上的 `pathlib.Path`。执行节点与运行环境信息（`runtime.enabled`、`runtime.node_id`、`runtime.project`、`runtime.gpus`、`runtime.tmp_dir`）通过 `from tarmac import runtime` 获取，重试次数和执行 ID（`job.attempt`、`job.execution_id`）通过 `job` 获取。

Python 上报使用非阻塞后台队列，并自动复用 HTTP 长连接和合并发送。`metrics()` / `result()` 遇到 `NaN`/`Inf` 会跳过该键并输出 stderr 告警，不会打断训练。可以将 `LogHandler()`（`from tarmac import LogHandler`）挂载到 Python 标准 `logging` 自动输出结构化日志。需要在退出前确认发送结果时，检查 `job.flush(timeout=5)` 的返回值。分布式任务只在主进程上报。

也可以用 `tarmac python vendor src/myapp` 将 SDK 放进项目包内，通过 `from myapp.tarmac import job, resources, runtime` 导入。升级时，`tarmac python vendor --update <dir>` 只更新未经修改的生成文件。

## 上报当前阶段

循环可用 `job.track(files, stage="导出")`，手动上报用 `job.progress(stage, current, total=None)`。`current` 表示已完成的数量。提供 `total` 后，Tarmac 自动计算百分比，悬停或点按百分比可查看计数。总量未知时省略 `total`，界面只显示计数。

例如，训练到 80% 时开始验证，验证结束后继续训练。进度条会依次显示 80%、0%、100%、80%。

```python
job.progress("Epoch 4/10", 80, 100)
job.progress("验证", 0, 20)
job.progress("验证", 20, 20)
job.progress("Epoch 4/10", 80, 100)
```

同一轮可以多次验证，每次都能到达 100%。任务是否完成看 `tarmac status <job_id>` 返回的 `jobs[0].status`。

阶段名按原文显示，同一循环内保持名称稳定。更换名称或将正计数归零时，Tarmac 会重新计时并估算阶段剩余时间。断点续跑时只传剩余项，例如 `job.track(remaining, stage="导出", initial=60, total=100)` 表示总共 100 项，已完成 60 项。

## 记录指标与结果

指标用 `phase` 分组，默认值为 `train`。阶段名称变化不会拆分曲线。同一轮多次验证时，用 `phase="val"` 和不同的 `step` 或带小数的 `metrics["epoch"]` 区分观测点。

只有 `job.message("训练开始")` 这样的显式消息会写入“状态消息”。`metrics` 中的轮次用于绘图，`result` 可以提交最终数值、文字结论或两者。

在**设置 → 数据、产物与保留**（或运行 `tarmac settings --report-digits N`）中选择「上报有效数字」，默认 6 位，可选 3–12 位或「保留原值」（`0`）。设置对之后派发的任务生效。SDK 和 HTTP 上报中的非整数指标、结果和步数会按此精度保存，例如 `1.23456789` 保存为 `1.23457`。排名和 CSV 使用保存值。「指标与图表」中的「显示小数位数」只影响网页展示。

## 临时命令

Worker 默认不修改 `PYTHONPATH`。临时命令可以用 `--inject-python` 启用 Worker 内置的 SDK，批次中则在对应任务上设置 `inject_python: true`。

```sh
tarmac run --inject-python -- uv run python -c 'from tarmac import job; job.metrics({"loss": 0.24})'
```

## 其他语言

在任务中向 Worker 注入的 `TARMAC_REPORT_URL` 提交 JSON 对象。每次执行都会分配包含专属 `exec_id` 和 `token` 的独立地址，因此在任务进程内直接请求即可自动绑定当前执行，无需在请求体中填写任务 ID。上报进度时同时填写 `stage` 和 `current`，有 `total` 时由 Tarmac 计算百分比。

```sh
curl -fsS --noproxy '*' --max-time 3 "$TARMAC_REPORT_URL" \
  -H 'Content-Type: application/json' \
  -d '{"stage":"Validation","current":5,"total":10,"phase":"val","metrics":{"epoch":4.5,"loss":0.24}}'
```

环境变量、结构化日志和投递确认详见[上报协议](../skills/tarmac/references/reporting.md)。
