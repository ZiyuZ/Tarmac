# 任务与批次

[文档目录](README.md) · [快速开始](../README.zh-CN.md) · [English](jobs.md)

每个任务都属于一个批次。`run` 默认创建新批次，`-b` 指定批次，`-n` 指定批内唯一的任务名。查日志用任务 ID，比较一组实验用批次 ID。将示例中的尖括号替换为实际值。

## 在远端执行命令

在项目目录查看可用的[执行节点](setup.zh-CN.md)，选定节点后提交任务。下面假设 `worker-01` 有可用的 GPU，且已经安装 uv。

```sh
tarmac node ls -t
tarmac run -t --node worker-01 -g 1 -- uv run python train.py
```

控制器会在派发前同步项目改动。CPU 任务可以省略 `-g 1`。用提交时返回的任务 ID 执行 `tarmac logs -f <job_id>` 查看实时日志。如果任务一直在排队，用 `tarmac diagnose <job_id>` 查看等待原因。

省略 `--node` 可自动选节点。`--require dataset-a,ssd` 要求同时具备两个标签，`--min-vram 16384` 要求每张申请的卡至少有 16 GiB 空闲显存。用 `--retries 1` 允许失败后再试一次，省略时沿用默认策略。

## 哪些文件会被执行？

`run` 新建批次时默认使用当前目录，追加任务时沿用批次的 `project_dir`。用 `-w DIR` 单独指定任务的源目录，或用 `-w ''` 跳过项目同步。控制器需要能访问这个目录。本机任务直接使用源文件，远端任务在派发时同步。排队期间修改代码可能影响执行内容。

在项目根目录创建可选的 `.tarmac.toml`。不同项目的目录同名时，分别设置不同的 `project`，避免共享远端工作区。

```toml
project = "vision-train"
sync_exclude = [".venv/", "checkpoints/", ".env"]
```

同步器读取根目录的 `.gitignore`，再应用 `sync_exclude`。同步只传输普通文件，跳过符号链接以及 `.git`、`.tarmac`、`.cache` 和 `.local` 目录。提交前检查依赖文件是否齐全、密钥文件是否已排除。谨慎使用 `--clean`，它会在同步前重置远端工作区。

多次运行共用的输入文件可以提前在目标节点[上传数据集或准备缓存](resources.zh-CN.md)。

## 提交有依赖关系的任务

将以下内容保存为 `batch.yaml`。第一个任务成功后，第二个任务才会运行。重复试验时请更换 `batch_id`，避免任务名冲突。

```yaml
batch_id: smoke-test
jobs:
  - name: prepare
    node: local
    command: ["echo preparing"]
  - name: verify
    node: local
    command: ["echo verified"]
    depends_on: [prepare]
```

```sh
tarmac submit batch.yaml
tarmac show -t smoke-test
tarmac result smoke-test
```

等两个任务都显示 `succeeded`，批次就完成了。提交请求超时时，先查批次再决定是否重提。完整字段见[批次格式](../skills/tarmac/references/submit.md)。

将 `project_dir` 设为项目在控制器上的绝对路径。单个任务可以用 `work_dir` 覆盖它。追加时两者都没填，就沿用原批次的项目目录。如果需要在批次完成后唤醒 Agent，请先[配置回调](../skills/tarmac/references/callbacks.md)，再将上面的提交命令换成 `tarmac submit --notify-self batch.yaml`。

## 更换批次通知接收方

要把排队中或运行中批次的通知转交给当前 Orca 或 Paseo 会话，在接收方会话里执行以下命令。

```sh
tarmac edit --batch --notify-self <batch_id>
tarmac show --batch <batch_id>
```

指定其他会话时，将 `--notify-self` 换成 `--notify orca:<会话ID>` 或 `--notify paseo:<Agent ID>`。回读时核对 `batch.notifier_ref` 和 `batch.notify_on`。只有显式指定 `--notify-on` 才会改变原策略，原来为 `none` 的批次仍保持静默。更换接收方只影响后续投递，不补发历史通知，也不会中断任务或调整队列。

在批次右上角的「…」菜单打开「批次配置」（或运行 `tarmac edit --batch`），可修改批次优先级（`--priority`）、失败策略（`--on-failure`）、通知渠道与接收方（`--notify`）、通知策略（`--notify-on`）、智能合并窗口（`--notify-debounce`）和批次项目目录（`--project-dir`，仅影响之后追加且未指定目录的任务）。只改通知策略并保留接收方，可运行 `tarmac edit --batch --notify-on batch_only <batch_id>`。

## 调整排队顺序

网页中，等待任务旁的 `#N` 是全局排队位置。点任务右侧的上下箭头或批次右上角的「…」调整顺序。临时验证可以单独移到队首，也可以先调整批内顺序，再整批前移。

```sh
tarmac reorder --front <job_id>                 # 单个任务移至全局队首
tarmac reorder --within-batch --front <job_id>  # 只在本批次内提前
tarmac reorder --batch --front <batch_id>       # 整批移至队首
```

用 `--back` 可以移至队尾。整批移动保留批内顺序，只影响当前还在控制器等待派发的任务。运行中的任务继续执行。排在前面的任务仍需满足依赖和资源要求。

如果希望某一批长期避让其他普通批次（包括之后新提交的批次），可以设置负优先级（默认 `0`，负数低优，正数高优）：

```sh
tarmac run --priority -10 -b sweep -- uv run python train.py
tarmac submit --priority -10 sweep.yaml
tarmac edit --batch --priority -10 <batch_id>
```

后续向该批次追加且未指定 `--priority` 的任务会自动继承批次优先级；修改批次优先级会同步更新该批所有尚未派发的排队任务。

## 暂停与恢复批次

想先跑一个临时验证时，打开原批次右上角的「…」，选择「暂停批次」。控制器会保留队列顺序，暂停派发该批的任务，包括新追加和待重试的任务。已经交给 Worker 的任务继续执行。其他批次照常调度。

```sh
tarmac pause <batch_id>
tarmac resume <batch_id>
```

暂停状态在重启后保留。暂停期间可以调序，恢复时按最新顺序派发。要停止某个运行中的任务，用 `tarmac cancel <job_id>`。

## 编辑和重试任务

可以编辑已失败的任务，或尚未分配节点和执行 ID 的排队任务。网页端在「运行详情」中选择「编辑任务」。失败任务保存后仍保持失败状态，点击「重试」或执行 `tarmac retry <job_id>` 即可重新排队。任务 ID、批次、排队位置、通知配置和执行历史都会保留。只有指定的字段会改变，例如用 `--after` 替换依赖列表。

```sh
tarmac edit --work-dir /path/to/project <job_id>
tarmac edit --retries 1 -g 1 --env BATCH_SIZE=16 <job_id> -- uv run python train.py
tarmac history -t <job_id>
```

`--retries 1` 表示本轮失败后最多再试一次，`0` 表示关闭自动重试。手动重试会重新计算次数，历史执行编号继续递增。自动重试期间不发送最终失败通知。可在「设置」中或用 `tarmac settings --default-max-retries 1` 设置新任务的默认值（0–10）。

省略 `--` 和后面的命令即可保留原命令。每次执行都会记录所用配置的版本号 `config_revision`。`history -t` 从新到旧列出各版本及对应的执行编号。省略 `-t` 可查看完整 JSON，包含命令和任务环境变量值，分享前请移除敏感信息。

## 查看结果

`tarmac result <job_id>` 返回本次执行的指标、结论和产物。对于[上报了指标](reporting.zh-CN.md)的任务，可以用 `tarmac compare --objective val/loss --goal min <batch_id>` 对比同批实验。

为 `compare` 加上 `--baseline <job_id>` 查看数值差异。需要上报的配置和全部指标汇总时，为 `result` 或 `compare` 加上 `--full`。

重试后，先用 `tarmac logs --list-attempts <job_id>` 查看执行历史，再用 `tarmac logs --attempt 1 --tail 40 <job_id>` 查看第一次执行的最后 40 行日志。运行 `tarmac pull -o ./out <job_id>` 拉取文件。多次执行会共用输出目录，请确认文件来自哪次执行。

比较时至少需要两个任务。上面的示例只打印文本。对比验证损失时，请选择上报了 `val/loss` 的实验批次。指定目标可以查看该指标最优时的整组观测，各列单独的最优值可能来自不同轮次。

需要处理卡住的任务、重试或释放空间时，参阅[排障与数据管理](operations.zh-CN.md)。
