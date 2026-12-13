# 任务上报

[任务与批次](jobs.zh-CN.md) · [English](reporting.md)

Tarmac 自动收集标准输出和错误日志。要在图表中查看指标，向 Python SDK 传入一个数值字典即可。

```python
import tarmac_job as job

job.metrics({"loss": 0.24})
```

Worker 通过 `PYTHONPATH` 提供内置模块。把代码保存为 `train.py`，在装有 uv 和 Python 3.9+ 的节点上用 `tarmac run -- uv run python train.py` 提交。

## 进度和结果

以下示例使用 tarmac-job 0.3。若 Worker 内置的还是 0.2，请先看[迁移说明](#迁移到-tarmac-job-03)。

用 `track` 包裹循环即可自动上报百分比。训练和验证使用同名指标，便于对比。以下示例使用模拟数据。

```python
import tarmac_job as job

job.progress(message="Training")
for epoch in job.track(range(1, 11)):
    job.metrics({"epoch": epoch, "loss": 1 / epoch})
    job.metrics({"epoch": epoch, "loss": 1.2 / epoch}, phase="val")

job.result({"best_epoch": 10}, conclusion="Validation loss reached 0.12.")
```

手动更新时，`job.progress(step=3, total=10, message="处理中")` 会上报 30% 和当前阶段。`result` 可以提交最终数值、文字结论或两者。进程退出码决定任务是否成功。

## 本地开发

假设项目与 Tarmac 仓库在同一父目录，在项目中执行 `uv run --with ../Tarmac/python python train.py`。脱离 Worker 时不会发送上报，日志和本地产物仍然可用。如果把目录依赖写进项目配置，所有解析依赖的机器都需要能访问该路径。

## 其他语言

在任务中向 Worker 提供的地址提交 JSON 对象。

```sh
curl -fsS --noproxy '*' --max-time 3 "$TARMAC_REPORT_URL" \
  -H 'Content-Type: application/json' \
  -d '{"phase":"val","percent":50,"metrics":{"epoch":5,"loss":0.24}}'
```

环境变量、结构化日志和投递确认详见[上报协议](../skills/tarmac/SKILL.md#5-in-job-environment--reporting-contract)。

## 迁移到 tarmac-job 0.3

这次 SDK 接口变更会影响已有脚本。请将脚本和 Worker 一起更新。HTTP 格式保持不变。

| 原调用 | 新调用 |
| --- | --- |
| `metrics(loss=x)` | `metrics({"loss": x})` |
| `message(text)` | `progress(message=text)` |
| `summary(score=x)` 和 `conclusion(text)` | `result({"score": x}, conclusion=text)` |
| `report(...)` | 根据数据使用上面的对应方法，配置用 `config(mapping)` |
| `log("read", size=n)` | `log("read", {"size": n})` |
| `Reporter.from_env()` | 直接调用模块函数，用 `job.flush(timeout=5)` 确认投递。需要同步请求时使用 HTTP。 |
| `get_logger`、`LogFormatter` | 用 `job.log("ready", logger="train")` 或沿用项目原有的标准输出日志。 |
| `save_text`、`save_json`、`save_artifact` | 用 `artifact(name)` 获取路径，通过 pathlib、json 或 shutil 写入 |
