# Tarmac 功能清单与分阶段路线图

## P0：核心闭环（MVP）

目标：跑通「Web UI 配好节点 → SSH 一键拉起 Worker → CLI 提交批次/任务 → 派发前同步 → 子进程执行与防孤儿 → 实时日志/进度 → 防抖通知与产物拉取」。

### 1. 基础架构与 Worker 托管
- [ ] 单二进制三入口：`tarmac server`（Controller）、`tarmac worker`（执行端）、`tarmac <cmd>`（CLI）。
- [ ] 纯 Go SQLite（`modernc.org/sqlite`）持久化：Batches、Jobs、JobDeps、Nodes、Notifiers、Metrics、Events。
- [ ] **全托管 Worker（默认模式）**：
  - [ ] 本机节点：Controller 直接拉起本地独立 `tarmac worker` 进程（免 SSH、免 rsync）。
  - [ ] 远端节点（Linux / WSL2）：Controller 探测远端架构（`uname -m`），通过系统 `ssh` 自动校验并上传二进制、自动生成 Bearer Token、独立会话启动 `tarmac worker`（监听 `127.0.0.1:<port>`）。
  - [ ] 系统 SSH 隧道（开启 `ServerAliveInterval=15` / `ServerAliveCountMax=3` Keepalive）+ 断线指数退避重连 + `execution_id` 状态对账（断网期间 Worker 继续运行不中断）；支持免密密钥与无副作用 `SSH_ASKPASS` 密码登录。
- [ ] Web UI 管理节点配置（SSH Host、远端目录、默认节点/优先级、标签、节点级环境变量、`nvidia_smi` 路径）与一键启停。

### 2. 任务提交、批次与队列控制
- [ ] 纯 CLI 创建与追加批次：`tarmac run [--batch B] [--name N] [--node gpu-01|auto] [--gpus 1|0] [--after JOB] [--retries 2] -- <cmd...>`。
- [ ] 未提供 `--name` 时自动生成可读随机名；同一 Batch 内名称唯一；具名任务复用稳定 `TARMAC_OUTPUT_DIR`（加 `flock` 文件锁，已成功任务需显式 `retry` 才允许重跑）。
- [ ] 轻量批量提交：`tarmac submit <file|->`（从 JSON/YAML 或 stdin 批量入库，不维护常驻配置文件）；支持批次导出为 JSON/YAML。
- [ ] 轻量 DAG 依赖（`--after`）与提交期环检测。
- [ ] 队列控制：取消（`cancel`）、重试（`retry`）、优先级调序（置顶/上移/下移）、节点暂停/恢复派发（`pause`/`resume`，不杀在跑任务）、终态归档（`archive`）。
- [ ] 全部查询命令原生支持 `--json` 输出，并配套提供面向 Coding Agent 的 `SKILL.md`。

### 3. 派发前同步与执行隔离
- [ ] **Sync-on-Dispatch（纯 Go 内置增量同步，零 `rsync` 依赖）**：远端节点同项目无在跑任务时，派发前复用现有 SSH 隧道执行纯 Go 清单比对 + `tar.gz` 增量同步（自动叠加 `.gitignore` 与可选 `.tarmac.toml` 排除规则及 `pre_sync`/`post_sync` 钩子）；自动记录 `git rev-parse HEAD`、dirty 状态及轻量 `git diff` 快照到 Job 记录。
- [ ] 纯 Shell 子进程执行（登录环境加载 `uv`/`conda` PATH，默认注入 `PYTHONUNBUFFERED=1`）+ `Setpgid` 进程组隔离 + `SIGTERM` 优雅退出转 `killpg` 强杀。
- [ ] 区分业务失败（消耗重试次数）、系统 OOM / `SIGKILL`（exit 137 明确标注）与维护停机/Ctrl+C（自动重排、不扣重试、不告警）。

### 4. 实时观测、通知与产物
- [ ] `stdout`/`stderr` 持久化落盘 + SSE 实时流 + ANSI/`\r` 清洗。
- [x] `TARMAC_REPORT_URL` 进度与指标上报接口，支持 [Python 内置模块、uv 目录安装和直接使用 `curl`](../README.zh-CN.md#进度与指标上报)。
- [ ] **产物回收**：注入 `TARMAC_OUTPUT_DIR`（保留远端，支持在线浏览与 `tarmac pull`）与 `TARMAC_ARTIFACTS_DIR`（结束自动回收，带体积上限保护），支持可选 `--collect "<glob>"` 兜底。
- [ ] **可插拔通知引擎**：
  - [ ] 渠道预设（Web UI 管理）：本地 `command` 模板（适配 Codex / Paseo / AGY 等）与 `webhook`。
  - [ ] 批次策略：`on_failure`（`continue` / `stop_batch`）+ `notify_on`（`smart` 带失败防抖合并窗口、`batch_only`、`every_job`、`failure_only`）。
- [ ] **内嵌现代 Web UI（`embed.FS`）**：节点管理与 GPU 状态、批次/任务队列、任务详情（实时日志流、进度、产物浏览下载、一键取消/重试）。

---

## P1：多机科研体验强化

目标：完善多机日常高频科研场景的观测与调度体验。

- [ ] **GPU 与系统监控增强**：
  - [ ] 纯 Go 解析 `nvidia-smi` 实时采集各卡显存/利用率/温度，支持多卡自动分配并以 `CUDA_DEVICE_ORDER=PCI_BUS_ID` + `GPU-UUID` 精准绑定 `CUDA_VISIBLE_DEVICES`。
  - [x] 外部显存占用检测（`external_busy`）：按单卡显存比例（默认 50%）或固定 MiB 阈值过滤，另行检查任务最低空闲显存。
  - [ ] 节点历史资源曲线（最近 1–24 小时 GPU/显存/CPU 趋势图）。
  - [ ] 节点磁盘剩余空间采集与派发前 `--min-disk` 准入检查。
- [ ] **节点标签与自动选节点增强**：
  - [ ] 支持 `--require tag1,tag2` 过滤具备指定数据集/权重或硬件能力的节点。
  - [ ] 节点不可用/无可行节点时，清晰展示逐节点拒绝原因。
- [ ] **指标可视化与批次对比**：
  - [ ] 任务详情页交互式学术风训练曲线（基于 **Observable Plot**，`Plot.crosshairX` 十字准星、EMA 平滑、多指标切换与 `best_epoch` 虚线标注）。
  - [ ] 批次详情页横向对比各任务最终指标，支持按列排序与极值高亮。
- [ ] **批次通知游标**：向已完成的批次追加新任务后，只针对新增终态任务触发汇总通知。

---

## P2：进阶扩展（按需演进）

- [ ] **三机分离支持**：当 Controller 独立部署在远端服务器时，支持 CLI 打包推送本地代码到 Controller staging，以及面向本机 Coding Agent 的远端通知中继。
- [ ] **产物与磁盘治理**：Web UI 查看各节点任务产物占用，支持按批次/保留天数手动确认清理（绝不静默删重要结果）。
- [ ] **Windows 原生 Worker 支持**（如需脱离 WSL2 直接在 Windows 跑任务）及可选零外部依赖传输（内置纯 Go SSH / 增量同步）。
- [ ] **开源发布与一键安装脚本**：GitHub Releases 自动构建 `linux/amd64`、`linux/arm64` 静态二进制。

---

## CLI 命令速览

```bash
# 启动控制面与 Web UI
tarmac server --listen 127.0.0.1:7700

# 提交单任务（自动归入单任务批；未指定 --name 时自动生成）
tarmac run --node gpu-01 -- ./scripts/train.sh

# 提交到指定批次、声明依赖与通知
tarmac run --batch exp-v1 --name extract --node gpu-01 -- ./scripts/extract.sh
tarmac run --batch exp-v1 --name train-s42 --after extract --notify codex:thread_xxx -- ./scripts/train.sh --seed 42

# 批量提交（从文件或 stdin）
tarmac submit batch.yaml

# 查询状态 / 日志 / 产物（均支持 --json 供 Agent 调用）
tarmac status --json
tarmac show <job_or_batch>
tarmac logs <job> -f
tarmac pull <job> [subpath]

# 队列与节点控制
tarmac cancel <job_or_batch>
tarmac retry <job>
tarmac archive <batch>
tarmac node pause gpu-01
tarmac node resume gpu-01
```
