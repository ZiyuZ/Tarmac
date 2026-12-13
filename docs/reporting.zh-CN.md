# 任务上报

[任务与批次](jobs.zh-CN.md) · [English](reporting.md)

Tarmac 自动收集标准输出和错误日志。要用 Python 上报进度和指标，可运行 `tarmac python --help` 查看 SDK 的函数签名和示例。

## 在项目中使用 SDK

用 `tarmac python vendor <dir>` 在指定源码目录生成 `tarmac.py`。试用时，在空目录中运行 `tarmac python vendor .`，再将以下示例保存为同目录下的 `train.py`。

```python
import tarmac as job

job.progress(message="Training")
for epoch in job.track(range(1, 11)):
    job.metrics({"epoch": epoch, "loss": 1 / epoch})
    job.metrics({"epoch": epoch, "loss": 1.2 / epoch}, phase="val")

job.result({"best_epoch": 10}, conclusion="Validation loss reached 0.12.")
```

`track` 自动上报循环进度。手动更新时，`job.progress(step=3, total=10, message="处理中")` 会上报 30% 和当前阶段。`result` 可以提交最终数值、文字结论或两者。

本地和 Worker 使用同一条 uv 命令。请确保两端装有 Python 3.9+ 和 uv，项目同步时包含 `tarmac.py` 和 `train.py`。在任务之外运行时不会发送上报，日志和本地产物仍然可用。

```sh
uv run python train.py
tarmac run -- uv run python train.py
```

也可以用 `tarmac python vendor src/myapp` 将 SDK 放进项目包内，通过 `from myapp import tarmac as job` 导入。升级时，`tarmac python vendor --update <dir>` 只更新未经修改的生成文件。

## 临时命令

Worker 默认不修改 `PYTHONPATH`。临时命令可以用 `--inject-python` 启用 Worker 内置的 SDK，批次中则在对应任务上设置 `inject_python: true`。

```sh
tarmac run --inject-python -- uv run python -c 'import tarmac as job; job.metrics({"loss": 0.24})'
```

## 其他语言

在任务中向 Worker 提供的地址提交 JSON 对象。

```sh
curl -fsS --noproxy '*' --max-time 3 "$TARMAC_REPORT_URL" \
  -H 'Content-Type: application/json' \
  -d '{"phase":"val","percent":50,"metrics":{"epoch":5,"loss":0.24}}'
```

环境变量、结构化日志和投递确认详见[上报协议](../skills/tarmac/SKILL.md#5-in-job-environment--reporting-contract)。
