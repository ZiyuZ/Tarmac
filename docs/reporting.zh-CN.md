# 任务上报

[文档目录](README.md) · [任务与批次](jobs.zh-CN.md) · [English](reporting.md)

Tarmac 自动收集标准输出和错误日志。要用 Python 上报进度和指标，可运行 `tarmac python --help` 查看 SDK 的函数签名和示例。

## 在项目中使用 SDK

用 `tarmac python vendor <dir>` 在指定源码目录生成 `tarmac.py`。试用时，在空目录中运行 `tarmac python vendor .`，再将以下示例保存为同目录下的 `train.py`。

```python
import tarmac as job

job.message("Training started")
for epoch in job.track(range(1, 11), unit="Epoch"):
    job.metrics({"epoch": epoch, "loss": 1 / epoch})
    job.metrics({"epoch": epoch, "loss": 1.2 / epoch}, phase="val")

job.artifact("score.txt").write_text("0.12", encoding="utf-8")
job.result({"best_epoch": 10}, conclusion="Validation loss reached 0.12.")
```

任务列表和详情显示同一组进度标签与百分比。比如 `track` 可以上报 `Epoch 3/10` 和 30%。手动上报时可用 `job.progress(30, label="正在处理")`。也可只更新标签或百分比，另一项保持不变。

只有 `job.message("训练开始")` 这样的显式消息会写入“状态消息”。`metrics` 中的轮次用于绘图，`result` 可以提交最终数值、文字结论或两者。

在**设置 → 指标与图表**中选择「上报有效数字」，默认 6 位，可选 3–12 位或「保留原值」。设置对之后派发的任务生效。SDK 和 HTTP 上报中的非整数指标、结果、步数和进度百分比会按此精度保存，例如 `1.23456789` 保存为 `1.23457`。排名和 CSV 使用保存值。「显示小数位数」只影响网页展示。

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

结果应包含验证损失 `0.12` 和文字结论，文件位于 `out/score.txt`。`job.artifact()` 在 `TARMAC_ARTIFACTS_DIR` 下生成路径，适合小文件。大文件可写入 `TARMAC_OUTPUT_DIR`，再用 `tarmac pull -o ./out <job_id> checkpoint.pt` 按路径下载。

用 `job.resource("imagenet")` 按名称读取[数据集和缓存](resources.zh-CN.md)，返回执行节点上的 `pathlib.Path`。

Python 上报使用后台队列。需要在退出前确认发送结果时，检查 `job.flush(timeout=5)` 的返回值。分布式任务只在主进程上报。

也可以用 `tarmac python vendor src/myapp` 将 SDK 放进项目包内，通过 `from myapp import tarmac as job` 导入。升级时，`tarmac python vendor --update <dir>` 只更新未经修改的生成文件。

## 临时命令

Worker 默认不修改 `PYTHONPATH`。临时命令可以用 `--inject-python` 启用 Worker 内置的 SDK，批次中则在对应任务上设置 `inject_python: true`。

```sh
tarmac run --inject-python -- uv run python -c 'import tarmac as job; job.metrics({"loss": 0.24})'
```

## 其他语言

在任务中向 Worker 提供的地址提交 JSON 对象。用 `label` 更新进度标签，用 `message` 记录需要保留的消息。

```sh
curl -fsS --noproxy '*' --max-time 3 "$TARMAC_REPORT_URL" \
  -H 'Content-Type: application/json' \
  -d '{"phase":"val","label":"Validating","percent":50,"metrics":{"epoch":5,"loss":0.24}}'
```

环境变量、结构化日志和投递确认详见[上报协议](../skills/tarmac/references/reporting.md)。
