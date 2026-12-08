<p align="center">
  <img src="docs/assets/logo.svg" alt="Tarmac" width="64" height="64" />
</p>

<h1 align="center">Tarmac</h1>

<p align="center">
  轻量、自托管的 GPU 任务队列与跨机执行工具。
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-zinc.svg" alt="MIT License" /></a>
  <img src="https://img.shields.io/badge/go-1.24+-00ADD8.svg" alt="Go" />
</p>

<p align="center">
  <a href="README.md">English</a> · <strong>简体中文</strong>
</p>

---

Tarmac 通过单个可执行文件在本机和远端 Linux/WSL2 GPU 机器上排队、派发并监控 Shell 命令，适用于中小规模机器学习与科研实验场景，避免引入 Slurm 或 Kubernetes 等重型集群编排系统的运维开销。

<p align="center">
  <img src="docs/assets/screenshot.webp" alt="Tarmac Web UI" width="100%" />
</p>

## 核心特性

- **单文件部署**：将控制面、执行端、CLI、SQLite 存储与 Web 界面打包为单一可执行文件，无需容器或外部数据库。
- **SSH 托管节点**：在 Web 界面配置远端 Linux/WSL2 节点，自动通过 SSH 分发程序并维护隧道连接，断网后远端任务持续运行。
- **增量工作区同步**：派发远端任务前自动同步改动文件，遵循 `.gitignore` 规则，无需手动同步代码。
- **GPU 与资源感知调度**：按节点采集 GPU 利用率、显存、CPU、内存与磁盘剩余空间，通过 `CUDA_VISIBLE_DEVICES` 分配显卡，自动避开被外部进程占用的 GPU。
- **批次管理与依赖**：支持将任务组织为批次、声明前置依赖（`--after`）、横向对比 train/test 指标，以及导出和重新提交批次清单。
- **日志、指标与产物**：实时查看日志流与训练曲线，任务结束后自动回收轻量产物，按需拉取远端输出目录文件。
- **通知与自动化**：支持在失败或整批结束时触发本地命令钩子或 Webhook，并提供支持 `--json` 输出的 CLI 与配套 Coding Agent Skill。

## 安装

从源码构建需要 Go 1.24+、Node.js、`pnpm` 与 [`just`](https://github.com/casey/just)：

```bash
git clone https://github.com/ZiyuZ/Tarmac.git
cd Tarmac
just build
```

构建完成后会在根目录生成独立的 `./tarmac` 可执行文件。

## 快速开始

启动控制面与 Web 界面：

```bash
./tarmac server --listen 127.0.0.1:7700
```

打开 `http://127.0.0.1:7700` 即可管理节点、监控队列与查看指标。首次启动会自动注册本机节点；远端 SSH 节点可在 **节点** 页面直接添加、测试连接并一键启动。

### 常用 CLI 命令

```bash
# 查看节点与队列状态
tarmac status --json

# 向批次提交 GPU 任务
tarmac run --batch exp-v1 --name train-s42 --node gpu-01 --gpus 1 -- \
  uv run python train.py --seed 42

# 向已有批次追加依赖前置任务的 CPU 评估任务
tarmac run --batch exp-v1 --name eval-s42 --after <train_job_id> --gpus 0 -- \
  uv run python eval.py

# 批量提交或导出批次清单
tarmac submit batch.yaml
tarmac export exp-v1 --format yaml

# 实时日志、任务详情与产物拉取
tarmac logs <job_id> -f
tarmac show <job_id> --json
tarmac pull <job_id> -o ./artifacts

# 队列与节点控制
tarmac cancel <job_id>
tarmac retry <job_id>
tarmac archive <batch_id>
tarmac node pause gpu-01
tarmac node resume gpu-01
```

## 进度与指标上报

每个任务运行时会自动注入 `TARMAC_OUTPUT_DIR`、`TARMAC_ARTIFACTS_DIR` 与 `TARMAC_REPORT_URL` 环境变量。业务脚本无需引入外部 SDK，通过标准 HTTP 请求即可上报进度与指标：

```python
import json
import os
import urllib.request


def report_progress(
    metrics: dict[str, float] | None = None,
    *,
    step: float | None = None,
    percent: float | None = None,
    message: str = "",
    phase: str = "train",
) -> None:
    url = os.environ.get("TARMAC_REPORT_URL")
    if not url:
        return
    payload: dict[str, object] = {
        "phase": phase,
        "message": message,
        "metrics": metrics or {},
    }
    if step is not None:
        payload["step"] = step
    if percent is not None:
        payload["percent"] = percent
    req = urllib.request.Request(
        url,
        data=json.dumps(payload).encode(),
        headers={"Content-Type": "application/json"},
    )
    try:
        urllib.request.urlopen(req, timeout=2)
    except Exception:
        pass

# 训练过程指标（展示为折线图）
# report_progress({"train_loss": 0.12, "val_mAP": 0.78}, step=epoch, percent=epoch * 100 / total)
#
# 最终评估指标（展示在摘要栏与批次横向对比表）
# report_progress({"test_mAP": 0.874, "test_loss": 0.19}, phase="test")
```

## 文档

- [架构与设计文档](docs/README.md)
- [Coding Agent Skill](skills/tarmac/SKILL.md)

## 致谢

本项目基于以下开源项目构建：[Go](https://go.dev/)、[modernc.org/sqlite](https://gitlab.com/cznic/sqlite)、[React](https://react.dev/)、[Tailwind CSS](https://tailwindcss.com/)、[Radix UI](https://www.radix-ui.com/)、[Observable Plot](https://observablehq.com/plot/) 与 [Lucide](https://lucide.dev/)。

## 许可证

[MIT](LICENSE)
