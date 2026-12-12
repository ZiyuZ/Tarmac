<p align="center">
  <img src="docs/assets/logo.svg" alt="Tarmac" width="64" height="64" />
</p>

<h1 align="center">Tarmac</h1>

<p align="center">
  面向 Coding Agent 与开发者的轻量、自托管任务队列与跨机执行工具。
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-18181b?style=flat-square" alt="MIT License" /></a>
  <img src="https://img.shields.io/badge/go-1.24+-00ADD8?style=flat-square" alt="Go" />
  <img src="https://img.shields.io/badge/agent--first-CLI%20%2B%20Skill-2563eb?style=flat-square" alt="Agent-First" />
</p>

<p align="center">
  <a href="README.md">English</a> · <strong>简体中文</strong>
</p>

---

Tarmac 通过单个可执行文件在本机和远端 Linux/WSL2 机器上排队、派发并监控 Shell 命令，适用于 Coding Agent 或开发者在本地迭代代码并将构建、评测、批量流水线或 GPU 训练等任务派发到远端节点的场景，避免引入 Slurm 或 Kubernetes 等重型编排系统的运维开销。

<p align="center">
  <img src="docs/assets/screenshot.webp" alt="Tarmac Web UI" width="100%" />
</p>

## Agent-First 设计

Tarmac 优先面向 Coding Agent（Codex、Claude Code、Paseo、Antigravity 等）与人工协作流程设计：

- **默认 JSON 的 CLI**：查询与控制命令默认直接输出规范 JSON，Agent 无需记忆额外参数；人工查看时可加 `-t` / `--text` 输出人类可读文本。
- **内置 Agent Skill**：直接随二进制打包分发，执行 `tarmac skill` 即可输出完整操作指南，或执行 `tarmac skill install` 一键将 [skills/tarmac/SKILL.md](skills/tarmac/SKILL.md) 安装到 `~/.agents/skills/tarmac/`。
- **防抖聚合回调通知**：支持通过本地命令钩子或 Webhook 在任务失败或整批结束时回调唤醒对应 Agent 会话，并自动合并短时间内的同类失败告警。

## 核心特性

- **单文件部署**：将控制面、执行端、CLI、SQLite 存储与 Web 界面打包为单一可执行文件，无需容器或外部数据库。
- **SSH 与直连 Worker**：既可通过 SSH 自动分发并维护远端节点隧道，也可在公用机器上常驻独立 `tarmac worker` 守护进程，通过密码签发专属 Token 免 SSH 接入，并按客户端隔离默认工作目录。
- **增量工作区同步**：派发远端任务前自动同步改动文件，遵循 `.gitignore` 规则，无需手动同步代码。
- **主机与可选 GPU 资源监控**：按节点采集 CPU、内存、磁盘剩余空间，以及（若存在）GPU 利用率与显存，支持通过 `CUDA_VISIBLE_DEVICES` 分配显卡并自动避开外部进程占用的 GPU。
- **批次管理与依赖**：支持将任务组织为批次、声明前置依赖（`--after`）、横向对比 train/test 指标，以及导出和重新提交批次清单。
- **日志、指标与产物**：实时查看日志流与训练曲线，任务结束后自动回收轻量产物，按需拉取远端输出目录文件。

## 安装

### 一键安装预编译版本

**Linux / WSL2**（安装到 `~/.local/bin/tarmac`）：

```bash
curl -fsSL https://raw.githubusercontent.com/ZiyuZ/Tarmac/main/install.sh | sh
```

**Windows**（PowerShell，安装到 `%USERPROFILE%\.local\bin\tarmac.exe`）：

```powershell
irm https://raw.githubusercontent.com/ZiyuZ/Tarmac/main/install.ps1 | iex
```

**升级更新**：安装后可随时在 Linux、WSL2 或 Windows 上原位自更新（自动校验 SHA-256）：

```bash
tarmac update          # 下载并替换为最新版本
tarmac update --check  # 仅检查是否有新版本
```

### 从源码构建

需要 Go 1.24+、Node.js、`pnpm` 与 [`just`](https://github.com/casey/just)：

```bash
git clone https://github.com/ZiyuZ/Tarmac.git
cd Tarmac
just build
```

构建完成后会在根目录生成独立的 `./tarmac` 可执行文件。

## 快速开始

启动控制面与 Web 界面（也可通过 `tarmac service install server` 注册为后台常驻服务）：

```bash
./tarmac server --listen 127.0.0.1:7700
```

若希望多人共用远端机器且不暴露 SSH，可在该机器上注册独立的 Worker 后台服务：

```bash
tarmac service install worker --listen 0.0.0.0:7701 --password <secret>
```

打开 `http://127.0.0.1:7700` 即可管理节点、监控队列与查看指标。首次启动会自动注册本机节点；SSH 与直连 Worker 节点均可在 **节点** 页面直接添加、测试连接并一键启动。

### GPU 调度

在 **设置 → 调度与执行 → 外部显存占用阈值** 中调整。默认按每张卡总显存的 50% 判断。例如，24 GiB 显卡已用 12 GiB 时仍可调度，超过 12 GiB 才跳过这张卡。可提高到 70%，也可切换到 MiB 设置固定上限。固定上限设为 0 可关闭这项检查。

控制端根据未分配显卡的已用显存估算外部占用，不区分进程。无法获取总容量时使用固定上限（初始值 1024 MiB）。修改会影响后续派发，包括已排队任务。已分配或预留的卡仍会跳过，任务的 `min_vram_mb` 仍须满足。旧版默认的 1024 MiB 会迁移为 50%，已明确选择固定模式的配置仍按固定值生效。节点页顶部的「全局显存阈值」会显示当前值，点击可跳到设置。

Worker 在后台采集 GPU 数据。探测失败或超过 5 秒时，Worker 继续返回最近一次成功的快照，同时提供采样时间 `gpu_sampled_at` 和异常原因 `gpu_probe_error`。控制端暂停向该节点派发新的 GPU 任务，采样恢复后自动继续。CPU 任务和运行中的任务不受此限制。可用 `tarmac show -t <job-id>` 查看排队原因。

### 版本与批次管理

运行 `tarmac version` 可查看本机 CLI 版本。网页侧栏和「服务状态」面板显示当前连接的控制端版本，数据来自 `GET /api/version`。

在「活跃批次」中点击「归档全部已完成」并确认数量，或用 `tarmac archive --completed` 直接执行。归档范围包括筛选隐藏的批次。只有非空批次且所有任务均已成功、失败、取消或阻塞时才会归档。可在「已归档」中恢复，也可用 `tarmac unarchive <batch_id>` 恢复单个批次。

### 常用 CLI 命令

```bash
# 查看节点与队列状态（默认输出 JSON；加 -t/--text 输出人类可读文本）
tarmac status
tarmac status -t

# 向批次提交任务（支持任意 Shell 命令；需要显卡时可指定 -g N）
tarmac run -b exp-v1 -n run-a --node worker-01 -- \
  ./scripts/run.sh --seed 42

# 向已有批次追加依赖前置任务的下游任务（如评测、构建或后处理）
tarmac run -b exp-v1 -n verify-a --after <upstream_job_id> -- \
  ./scripts/verify.sh --seed 42

# 批量提交或导出批次清单
tarmac submit batch.yaml
tarmac export -f yaml exp-v1

# 实时日志、任务详情与产物拉取
tarmac logs -f <job_id>
tarmac show <job_id>
tarmac pull -o ./artifacts <job_id>

# 查看或一键安装内置 Agent Skill
tarmac skill
tarmac skill install

# 队列、节点与后台服务控制
tarmac cancel <job_id>
tarmac retry <job_id>
tarmac reorder --front <job_id>
tarmac archive <batch_id>
tarmac node pause worker-01
tarmac node resume worker-01
tarmac service status
```

### 批次 YAML 格式示例

可通过 `tarmac submit batch.yaml`（或标准输入 `tarmac submit -`）一次提交多个带依赖的任务：

```yaml
batch_id: exp-v1
project_dir: /path/to/project
jobs:
  - name: step-1
    command: ["./scripts/run.sh", "--seed", "42"]
    node: worker-01           # 节点 ID 或 "auto"
    gpus: 0                   # 可选：>0 表示申请 GPU
  - name: step-2
    command: ["./scripts/eval.sh", "--seed", "42"]
    node: auto
    gpus: 0
    depends_on: ["step-1"]    # 可引用同批次内任务名或已有任务 ID
```

## 进度与指标上报

### 在 Worker 上用 uv 运行

新版 Worker 会把内置的 `tarmac_job` 模块目录追加到 `PYTHONPATH`。使用 Python 3.9+ 的任务可以直接 `import tarmac_job as job`。如果节点已安装 [uv](https://docs.astral.sh/uv/)，在训练项目根目录提交即可，无需给项目添加 SDK 依赖。

```bash
tarmac run -n train -- uv run python train.py
```

如需一张 GPU，在 `--` 前加 `-g 1`。Worker 会注入任务标识（`TARMAC_JOB_ID`、`TARMAC_JOB_NAME`、`TARMAC_BATCH_ID`）、目录（`TARMAC_OUTPUT_DIR`、`TARMAC_ARTIFACTS_DIR`）和上报地址（`TARMAC_REPORT_URL`）。SDK 自动读取这些变量，只依赖 Python 标准库。

### 在本地用 uv 加载 SDK

uv 可以直接从 Tarmac 仓库的 [`python/`](python/) 目录安装 `tarmac-job`，无需手动构建 wheel 或发布到 PyPI。下面假设训练项目和 `Tarmac/` 是同级目录，命令在训练项目中执行。

```bash
# 只在本次运行中使用 SDK
uv run --with ../Tarmac/python python train.py

# 要长期使用，在已有的 uv 项目里添加目录依赖
uv add ../Tarmac/python
uv run python train.py
```

如果同时在开发 SDK，添加依赖时用 `uv add --editable ../Tarmac/python`。在 Tarmac 仓库根目录运行 `just sdk-test` 可测试目录安装。

**跨机运行时注意路径。** `uv add` 会把本地路径写进项目配置。远端同步通常只包含任务工作目录。若节点上没有 `../Tarmac/python`，uv 可能在启动脚本前就报错。远端任务优先使用 Worker 内置模块，本地调试用 `uv run --with`。

如果项目需要显式声明依赖，且各节点都能访问仓库，可用 `uv add "git+https://github.com/ZiyuZ/Tarmac.git#subdirectory=python"` 并同步 `uv.lock`。若旧 Worker 无法访问仓库，可在脚本所在目录用新版 CLI 导出模块，并确保同步包含该文件。

```bash
test -e tarmac_job.py || tarmac python > tarmac_job.py
```

### 上报示例

用 `message` 记录阶段切换，用 `metrics` 上报训练指标。`job.progress(45)` 上报的百分比只用于更新任务进度。用 `summary` 或 `phase="test"` 上报的最终指标会出现在测试摘要和批次对比中。

```python
import tarmac_job as job

epoch = 7
job.progress(step=epoch, total=100)                    # 按 7% 更新进度条
job.metrics(step=epoch, loss=0.62, lr=1e-7)            # 默认 phase="train"
job.message("evaluating")                              # 阶段切换提示
job.metrics({"test/AP": 0.87}, phase="test")           # 测试摘要与批次对比
job.summary({"test/AP": 0.87, "test/loss": 0.19})      # 最终汇总指标

path = job.artifact("predictions.json")                # 位于 $TARMAC_ARTIFACTS_DIR 内
path.write_text('{"ok": true}')

print("普通 stdout/stderr 会实时进入 Logs 面板")
job.log("training", level="INFO", epoch=epoch, loss=0.62)
job.get_logger("train").warning("学习率偏高")
```

训练表格和曲线共用上报的 `step`，默认标为 **Epoch**。按训练步上报时，可在「设置 → 外观与语言」中切换为 **Step**。指标可显示 1–6 位小数，默认 4 位，整数直接显示。这些设置不改变原始数据。

指标名可用 `train/loss` 和 `val/AP` 这类前缀分组。同一阶段和同一 `step` 的分次上报合并展示，重复字段取最新值。自动布局在曲线超过 5 条或数值跨度相差过大时切换为分图。分图共用横轴，悬停可同步查看同一轮的数值。叠加模式下悬停图例可预览单条曲线，点击可多选。表头箭头标出每列取最小值还是最大值。

在任务队列点击活动提示可查看节点心跳、最近日志、任务上报和 CPU 活动。新版 Linux 和 WSL Worker 每 2 秒采样进程组。连续静默 2 分钟只会提示，任务仍可能在等待数据。GPU 利用率包含同卡的其他进程。

任务重试后，页面只显示本次运行的指标。`GET /api/jobs/{id}/metrics` 可查询历次运行的指标，追加 `?attempt=current` 可只查本次。

当 `TARMAC_REPORT_URL` 未设置时，上报调用均为静默 no-op，因此同一脚本可在本地直接运行（`job.artifact()` 仍会正常写入本地产物目录）。若希望缺少配置或上报失败时直接抛错，可使用 `job.Reporter.from_env(strict=True)`：

```python
reporter = job.Reporter.from_env(strict=True)
reporter.progress(50)
```

也可以直接使用 `curl`：

```bash
# 上报训练过程指标
curl -sf -X POST "$TARMAC_REPORT_URL" \
  -H "Content-Type: application/json" \
  -d '{"step": 10, "percent": 50, "phase": "train", "metrics": {"train_loss": 0.12, "val_mAP": 0.78}}'

# 上报最终测试指标（展示在 Test Summary 与批次对比表）
curl -sf -X POST "$TARMAC_REPORT_URL" \
  -H "Content-Type: application/json" \
  -d '{"phase": "test", "metrics": {"test_mAP": 0.874, "test_loss": 0.19}}'
```

任务或批次完成后的 Agent 通知（Paseo 流程）请参见 [skills/tarmac/SKILL.md](skills/tarmac/SKILL.md) 中的 notifier 流程。

## 文档

- [架构与设计文档](docs/README.md)
- [Coding Agent Skill](skills/tarmac/SKILL.md)

## 致谢

本项目基于以下开源项目构建：[Go](https://go.dev/)、[modernc.org/sqlite](https://gitlab.com/cznic/sqlite)、[React](https://react.dev/)、[Tailwind CSS](https://tailwindcss.com/)、[Radix UI](https://www.radix-ui.com/)、[Observable Plot](https://observablehq.com/plot/) 与 [Lucide](https://lucide.dev/)。

## 许可证

[MIT](LICENSE)
