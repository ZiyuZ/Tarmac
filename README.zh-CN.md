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

控制端根据未分配显卡的已用显存估算外部占用，不区分进程。无法获取总容量时使用固定上限（初始值 1024 MiB）。修改会影响后续派发，包括已排队任务。已分配或预留的卡仍会跳过，任务的 `min_vram_mb` 仍须满足。旧版本已保存的 MiB 设置会保留。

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
tarmac export exp-v1 -f yaml

# 实时日志、任务详情与产物拉取
tarmac logs <job_id> -f
tarmac show <job_id>
tarmac pull <job_id> -o ./artifacts

# 查看或一键安装内置 Agent Skill
tarmac skill
tarmac skill install

# 队列、节点与后台服务控制
tarmac cancel <job_id>
tarmac retry <job_id>
tarmac reorder <job_id> --front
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

每个任务运行时会自动注入 `TARMAC_OUTPUT_DIR`、`TARMAC_ARTIFACTS_DIR` 与 `TARMAC_REPORT_URL` 环境变量。业务脚本无需引入 SDK，通过普通 HTTP 请求即可上报进度、阶段状态、训练曲线与最终测试指标。

请将**进度**（`percent`、`step`）、**状态消息**（`message`，仅在阶段切换时发送）与**数值指标**（`metrics`，仅在产出指标时发送）分开上报——只有包含 `metrics` 的请求才会写入指标曲线与数据表，`phase: "test"` 则用于 Test Summary 卡片与批次对比表：

**Python（使用 `httpx` / `requests` 精简写法）**

```python
import os
import httpx


def report(payload: dict) -> None:
    if url := os.environ.get("TARMAC_REPORT_URL"):
        try:
            httpx.post(url, json=payload, timeout=2)
        except Exception:
            pass

# 示例：
# report({"message": "evaluating"})                                          # 阶段切换提示
# report({"percent": 45, "step": 7})                                         # 进度条更新
# report({"phase": "train", "step": 7, "metrics": {"loss": 0.62}})           # 指标曲线/数据表
# report({"phase": "test", "metrics": {"test/AP": 0.87}})                    # 测试摘要与批次对比
```

<details>
<summary>零第三方依赖 Python（标准库）与 curl 示例</summary>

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
```

```bash
# 上报训练过程指标
curl -sf -X POST "$TARMAC_REPORT_URL" \
  -H "Content-Type: application/json" \
  -d '{"step": 10, "percent": 50, "phase": "train", "metrics": {"train_loss": 0.12, "val_mAP": 0.78}}'

# 上报最终测试指标（展示在 Test 摘要栏与批次横向对比表）
curl -sf -X POST "$TARMAC_REPORT_URL" \
  -H "Content-Type: application/json" \
  -d '{"phase": "test", "metrics": {"test_mAP": 0.874, "test_loss": 0.19}}'
```

</details>

## 文档

- [架构与设计文档](docs/README.md)
- [Coding Agent Skill](skills/tarmac/SKILL.md)

## 致谢

本项目基于以下开源项目构建：[Go](https://go.dev/)、[modernc.org/sqlite](https://gitlab.com/cznic/sqlite)、[React](https://react.dev/)、[Tailwind CSS](https://tailwindcss.com/)、[Radix UI](https://www.radix-ui.com/)、[Observable Plot](https://observablehq.com/plot/) 与 [Lucide](https://lucide.dev/)。

## 许可证

[MIT](LICENSE)
