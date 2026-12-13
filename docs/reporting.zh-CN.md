# 任务上报

[任务与批次](jobs.zh-CN.md) · [English](reporting.md)

Tarmac 自动收集标准输出和错误日志。要在图表中查看指标，向 Python SDK 传入一个数值字典即可。

```python
import tarmac_job as job

job.metrics({"loss": 0.24})
```

Worker 通过 `PYTHONPATH` 提供内置模块。把代码保存为 `train.py`，在装有 uv 和 Python 3.9+ 的节点上用 `tarmac run -- uv run python train.py` 提交。

## 进度和结果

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
