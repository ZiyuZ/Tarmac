# Tarmac 架构与核心设计

## 1. 系统拓扑与三角色模型

Tarmac 在逻辑上划分三个角色，支持灵活合并或分离：

```text
┌────────────────────────────┐         HTTP/JSON          ┌──────────────────────────────┐
│  Dev / AI Agent 节点       │ ─────────────────────────▶ │  Controller (tarmac server)  │
│  - 代码编辑 / Coding Agent │                            │  - SQLite 状态权威           │
│  - tarmac CLI (短生命周期) │ ◀───── 本地通知 Hook ───── │  - 调度队列 / 批次 / 依赖    │
└────────────────────────────┘                            │  - SSH 托管 & 派发前同步     │
                                                          │  - 内嵌 Web UI (embed.FS)    │
                                                          └──────────────┬───────────────┘
                                                                         │
                                      ┌──────────────────────────────────┴──────────────────────────────────┐
                                      │ 本地子进程 (免 SSH / 免 rsync)                                      │ SSH 隧道 + 自动 Token
                                      ▼                                                                     ▼
                       ┌──────────────────────────────┐                                      ┌──────────────────────────────┐
                       │  本机 Worker (tarmac worker) │                                      │  远端 Worker (tarmac worker) │
                       │  - 127.0.0.1:<port>          │                                      │  - 127.0.0.1:<port> (独立会话)│
                       │  - 进程组执行 & GPU 采集     │                                      │  - 断连保活 & 本地状态落盘   │
                       └──────────────────────────────┘                                      └──────────────────────────────┘
```

### 角色与进程边界
* **Dev / AI Agent 节点**：不运行常驻进程，仅通过短生命周期的 `tarmac` CLI（或 HTTP API）交互。
* **Controller（`tarmac server`）**：唯一常驻控制面与状态权威（SQLite + 调度循环 + 通知引擎 + Web UI）。**v1 默认 Controller 运行在代码所在的开发机上**（可直接 `rsync` 代码并触发本地 Agent 通知）；后期如需将 Controller 独立部署到远端服务器，可扩展“CLI 上传代码包 + 远端通知中继”。
* **Worker（`tarmac worker`）**：只负责单机任务执行、进程树回收、GPU/磁盘状态采集、日志与产物本地持久化。
  * **本机节点**：由 Controller 直接在本地拉起独立的 `tarmac worker` 后台进程（不走 SSH、不执行 `rsync`），既保持与远端逻辑完全一致，也避免 Controller 重启时误杀本机正在运行的训练任务。
  * **远端节点（Linux / WSL2）**：由 Controller 通过 SSH 全托管部署与拉起（v1 暂不支持原生 Windows 节点）。

---

## 2. 全托管 Worker 与 SSH 断连保活

### 2.1 一键托管生命周期
用户在 Web UI 配置节点（SSH Host / Alias、远端工作根目录、标签、环境变量、`nvidia-smi` 路径等）并点击启动后，Controller 自动完成：
1. 通过 SSH 连接目标节点（复用用户 `~/.ssh/config` 与密钥）。
2. 检查 `~/.local/share/tarmac/tarmac` 是否存在及哈希是否匹配，缺失或版本不一致时自动上传对应架构的静态二进制。
3. 自动生成并持久化该节点的随机 Bearer Token。
4. 以独立会话（`setsid` / detached）后台启动 `tarmac worker --listen 127.0.0.1:<port>`，将服务日志写入 `~/.local/share/tarmac/worker.log`。

### 2.2 为什么 SSH 断开不会导致任务失败
* **执行与连接解耦**：Worker 以独立进程会话（`setsid` / detached）运行在远端节点上，SSH 连接断开**不会**向 Worker 或训练子进程发送 `SIGHUP`，正在运行的任务继续正常执行，日志、指标与退出状态持续写入 Worker 本地目录。
* **系统 SSH 隧道 + Keepalive**：Worker 仅监听远端 `127.0.0.1:<port>`（无需暴露局域网端口、无需配 WSL2 防火墙），Controller 调用系统 `ssh` 建立本地端口转发隧道（`-N -L ... -o ServerAliveInterval=15 -o ServerAliveCountMax=3`）并携带自动生成的 Bearer Token 通信。
  * 调用系统 `ssh` 可 100% 原生继承 `~/.ssh/config`（别名如 `gpu-01`、`ProxyJump`、密钥代理），避免纯 Go SSH 库解析复杂配置踩坑；对于仅支持密码登录的节点，利用 OpenSSH 原生 `SSH_ASKPASS` + `SSH_ASKPASS_REQUIRE=force` 由 `tarmac` 自身充当极简 askpass helper（**不修改远端服务器配置、不依赖 `sshpass`、`ssh` 与 `rsync` 通用**，密码可选仅驻留内存或本地加密保存）。传输层通过 Go 接口抽象，后续可按需扩展纯 Go SSH 或内置同步引擎以进一步减少外部依赖。
  * 托管部署前先探测远端架构（`uname -m`）：与本机一致时直接上传自身静态二进制，跨架构时明确提示或从本地缓存上传对应架构二进制。
* **断线对账（Reconciliation）**：当网络波动或 45 秒 Keepalive 超时触发断线时，Controller 指数退避自动重连；连上后向 Worker 查询当前任务与已完工未认领的 `execution_id` 列表，立即同步最新状态、续传缺失字节偏移的日志，并在任务已结束时直接进入产物回收与通知流程。
* **防脏写校验**：每次派发生成唯一 `execution_id`，Worker 上报和 Controller 认领均携带该 ID，确保迟到的旧执行消息绝不会覆盖重试后的新状态。

---

## 3. 代码同步策略（Sync-on-Dispatch）

为彻底避免“同步覆盖正在运行的任务代码”和 `git worktree` 的额外复杂度，采用 **派发前按需同步**：

* **触发时机**：不维护后台常驻同步进程，也不做空闲轮询同步；仅在 **Controller 即将向远端 Worker 派发新任务，且该 Worker 上没有同项目任务正在运行** 时执行一次内置纯 Go 增量同步（零外部 `rsync` 依赖）。
* **内置纯 Go 增量同步协议**：直接复用 Controller ↔ Worker 现有的 HTTP over SSH 隧道：
  1. Controller 扫描本地工作区（按 `.gitignore` 与 `.tarmac.toml` 过滤），生成 `{path, size, sha256, mode}` 清单发往 Worker `POST /sync/plan`；
  2. Worker 对比目标目录返回需要上传的差异文件列表与待清理多余文件；
  3. Controller 仅将变化文件流式打包为 `tar.gz` 发往 `POST /sync/apply`，Worker 解压并保留文件权限，实现全平台（Linux / WSL2 / Windows / macOS）零外部依赖同步。
* **排队串行保护**：如果远端 Worker 正在执行任务 A，新提交的任务 B 留在队列中等待；任务 A 结束后，派发任务 B 前再执行一次增量同步，保证任务 B 拿到最新代码且不干扰任务 A。
* **过滤规则与钩子**：自动读取项目 `.gitignore`，并支持项目根目录可选 `.tarmac.toml` 补充 `sync_exclude`、`pre_sync` / `post_sync` 钩子（如锁文件变化时触发环境同步）。
* **实验代码快照（零负担可复现）**：每次派发同步时，Controller 自动记录当前工作区的 `git rev-parse HEAD` 与 `git status --short`；若有未提交改动，顺手将轻量 `git diff` 文本快照（通常几 KB）存入该 Job 记录，便于事后回溯与 AI Agent 分析实验差异。
* **本机跳过**：本机 Worker 与 Controller 共享同一工作区路径时，直接跳过同步步骤（但仍记录 Git 快照）。

---

## 4. 批次（Batch）、任务（Job）与数据模型

**SQLite 是唯一事实来源**，不需要维护常驻 YAML 任务文件。

### 核心实体
* **Batch（批次 / 任务组）**
  * 所有任务天然归属一个 Batch（不指定 `--batch` 时自动创建单任务 Batch）。
  * 支持**随时向已有 Batch 追加新任务**（`tarmac run --batch <id> ...`）。
  * 记录批次级策略：`on_failure`（`continue` / `stop_batch`）、`notify_on`、`notifier` 配置、以及**汇总通知游标**（追加新任务后只汇总新增完成的部分）。
* **Job（任务）**
  * 拥有全局唯一 ID 与可读名称（`--name`；未提供时自动生成可读随机名）。同一 Batch 内 `--name` 强制唯一。
  * **具名任务复用稳定输出目录**（`<worker_data_dir>/jobs/<batch>/<job_name>/`），重试或重跑时业务脚本可自行读取已有 checkpoint 断点续训；已 `succeeded` 的具名任务不能被同名 `run` 静默覆盖，必须显式执行 `tarmac retry <job>` 或更换名称。
  * Worker 对正在执行的具名任务目录加文件锁（`flock`），防止异常重连或并发操作写坏输出目录。
  * 状态机：`queued → syncing → running → collecting → succeeded / failed / cancelled`。
  * 支持轻量依赖 `depends_on`（`--after <job>`，提交时做环检测；上游最终失败则下游标记为 `blocked/failed`）。
  * 区分失败来源：业务异常/非零退出消耗 `max_retries`（默认可配，自动排到队尾重试）；非用户取消的 `SIGKILL` / `exit 137` 明确标注“疑似系统 OOM / SIGKILL”；维护停机/Ctrl+C 导致的 `stopped` 自动重新排队，**不消耗重试、不触发失败通知**。
* **Node（节点）**
  * 全部在 Web UI 管理并存入 SQLite：连接方式（`local` / `ssh`）、优先级（`priority`）、是否默认节点、暂停派发状态（`paused`）、标签（`tags`，如 `4090`、`dataset-a`、`fast-ssd`）、节点级环境变量（如各机不同的数据集/权重根路径）、自定义 `nvidia_smi` 路径。

---

## 5. 资源感知、调度与进程执行

* **GPU 采集与外部占用检测（零 CGO）**：Worker 通过纯 Go 调用并解析 `nvidia-smi --query-gpu=index,uuid,name,memory.total,memory.free,memory.used,utilization.gpu --format=csv,noheader,nounits`（优先复用成熟纯 Go 轻量封装或精简解析模块），兼容原生 Linux 与 WSL2（支持节点级配置 `/usr/lib/wsl/lib/nvidia-smi`）。
  * **防外部进程撞显存**：派发前检查目标 GPU 的实际已用/空闲显存；若存在非 Tarmac 进程占用（如已用显存超阈值），标记为 `external_busy` 暂不派发并在 CLI/UI 明确提示，避免静默 CUDA OOM。
* **调度与并发模型**：
  * **单卡串行 + UUID 精准绑定**：每张 GPU 默认作为 1 个独占槽位，派发时注入 `CUDA_DEVICE_ORDER=PCI_BUS_ID` 并使用 `GPU-UUID`（或明确索引）设置 `CUDA_VISIBLE_DEVICES`，避免多卡序号漂移；多机之间天然并行。
  * **CPU 槽位**：`--gpus 0` 的轻量分析/画图任务走独立 CPU 槽位，不阻塞 GPU 训练。
  * **节点选择**：优先尊重用户或 AI Agent 显式指定的 `--node`；若未指定（`--node auto`），按「满足 `--require` 标签 → 默认节点 / 节点 `priority` 优先级 → 当前空闲」简单匹配，无可行节点时明确给出逐节点拒绝原因。
* **进程执行与防孤儿**：
  * Worker 通过登录环境（如 `bash -lc`）以独立进程组（`Setpgid: true`）拉起命令，保证 `uv` / `conda` 等 PATH 正常加载，并默认注入 `PYTHONUNBUFFERED=1`（允许用户覆盖），防止 Python 管道全缓冲导致实时日志卡住或崩溃前丢失最后堆栈。
  * 取消或超时时先向进程组发送 `SIGTERM`（默认宽限 5 秒），超时后发送 `SIGKILL`（`killpg`）清理整棵子进程树。

---

## 6. 实时日志、零依赖指标与产物回收

### 6.1 环境变量协议
Worker 启动任务子进程时自动注入：
* `TARMAC_JOB_ID` / `TARMAC_JOB_NAME` / `TARMAC_BATCH_ID`
* `TARMAC_OUTPUT_DIR`：任务完整输出目录（长期留在 Worker，支持 Web UI 浏览与 `tarmac pull` 按需拉取，也用于业务保存 checkpoint）。
* `TARMAC_ARTIFACTS_DIR`：轻量交付目录（默认 `$TARMAC_OUTPUT_DIR/artifacts`），写入或软链到此目录的文件在任务结束后自动回收到 Controller。
* `TARMAC_REPORT_URL`：本机 Worker 暴露的轻量进度/指标上报地址（`http://127.0.0.1:<port>/report/<execution_id>`）。

### 6.2 零侵入指标与日志
* **Python 上报模块**。Worker 启动时将内嵌的 `tarmac_job.py` 写入临时目录，并将目录追加到任务的 `PYTHONPATH`。`uv run python train.py` 可直接导入模块，Worker 无需修改项目依赖或虚拟环境。本地运行可用 [uv 从源码目录临时加载或安装](../README.zh-CN.md#在本地用-uv-加载-sdk)。
* **日志**：`stdout` / `stderr` 持久化落盘（带单任务日志上限/分段防爆盘保护），支持按字节偏移增量拉取和 SSE 实时推送；前端默认加载尾部窗口按需向上翻页，并清洗 ANSI 控制符与 `\r`（兼容 `tqdm` / `rich` 不刷屏）。
* **进度与指标曲线**：脚本向 `$TARMAC_REPORT_URL` POST JSON（如 `{"step": 10, "percent": 40, "metrics": {"train_loss": 0.12, "mAP": 0.78}}`），Worker 追加记录为时间序列并同步给 Controller，Web UI 自动渲染实时进度条、交互式训练曲线和批次指标对比表，无需业务写专用文件格式或接入 SDK。

### 6.3 零耦合产物回收
1. **自动回收**：任务结束后自动拉回 `TARMAC_ARTIFACTS_DIR` 内的轻量产物（带默认体积上限如 100MB，超限告警不中断）。
2. **零改代码兜底**：提交时可选传 `--collect "*.json,*.png"`，按 glob 从 `TARMAC_OUTPUT_DIR` 匹配回收，完全不侵入业务脚本。
3. **按需拉取**：大文件（如模型权重、checkpoint）默认留在 Worker，随时可通过 Web UI 文件浏览器下载或 `tarmac pull <job> [path]` 拉回。

---

## 7. 可插拔通知引擎（防刷屏聚合）

将 **渠道（Notifier）** 与 **触发策略（Policy）** 解耦：

* **可插拔渠道（Web UI 预设管理）**：
  * `command`：在 Controller 本机执行命令模板，天然适配各类 Coding Agent（如 `codex queue`、`paseo`、自定义脚本）或桌面通知。
  * `webhook`：HTTP POST 结构化 JSON（含批次/任务状态、退出码、耗时、最后 N 行错误摘要及排错命令）。
  * 提交时 AI Agent 显式声明渠道与目标（如 `--notify codex:<thread_id>`）。
* **批次失败与通知策略**：
  * `on_failure`：`continue`（默认，仅阻断下游依赖）或 `stop_batch`（首次最终失败即取消批内剩余排队任务）。
  * `notify_on`：
    * `smart`（默认）：任务最终失败后开启一个**防抖合并窗口**（默认 30–60 秒可配），窗口内同批次继续出现的失败合并为一条告警发出；若整批在窗口内全部结束，则直接合并为一条批次汇总通知。整批正常完成时只在全部终态后发一条汇总，彻底避免刷屏。
    * `batch_only`：仅整批全部终态时发一次汇总。
    * `every_job` / `failure_only`：按需选用。

---

## 8. 内嵌 Web UI 技术选型

* **单二进制轻量保证**：前端仅在**编译期**构建为静态产物（`web/dist`），通过 Go `embed.FS` 打包进单个二进制；**运行期零 Node.js 依赖**，体积增量仅约 200–300KB（gzip）。
* **选定栈**：
  * **框架**：**React（或 Svelte 5）+ Vite + Tailwind CSS**。内置**浅色（默认）/ 深色双主题**切换；处理 SSE 实时日志流、多任务指标对比表、节点配置弹窗时组件边界清晰、交互顺滑。
  * **主绘图库**：**[Observable Plot](https://observablehq.com/plot/)**（D3 团队出品）。天生具备现代学术出版物（*Distill.pub / Nature*）审美，SVG 矢量清晰，且原生内置 `Plot.crosshairX`（交互式十字准星与多曲线悬浮数值）和 `Plot.ruleX`（`best_epoch` 虚线标注），体积轻盈，非常适合训练曲线与多实验对比。
