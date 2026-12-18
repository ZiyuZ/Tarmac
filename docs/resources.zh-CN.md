# 复用数据集和缓存

[文档目录](README.md) · [任务与批次](jobs.zh-CN.md) · [English](resources.md)

给执行节点上的文件或目录起个名字，任务就能按名称使用它。上传的文件和登记的已有路径都适用。清理批次不会删除资源，Tarmac 也不会跨节点复制资源。

## 查找和使用资源

在项目目录下查看任务在 `worker-01` 上可用的资源。请将节点和资源名换成自己的。

```sh
tarmac resource ls --node worker-01
tarmac resource path --node worker-01 -t imagenet
```

根目录列表合并项目资源和节点共享资源。同名时项目资源优先，同一范围内重名会报错。加 `--shared` 可只查节点共享资源。在 `ls` 后加 `--query TEXT` 可按名称或路径筛选，加 `--paths` 可获取名称到节点绝对路径的 JSON 映射。

[Python SDK](reporting.zh-CN.md) 按顶层资源的完整名称查找，返回 `pathlib.Path`。子路径可直接拼接在返回值后。找不到名称时抛出 `KeyError`。

```python
from tarmac import resources

train = resources.path("imagenet") / "train"
```

每次执行时，任务通过环境变量 `TARMAC_RESOURCES`（JSON 对象）获得当时可见的名称和路径。之后的改动仅影响后续执行。使用前请检查访问权限和数据版本。

## 添加资源

在「资源」页选择「项目资源」或「节点共享」，上传本地文件或登记节点上已有的绝对路径。命令行也支持上传整个目录。

```sh
tarmac resource put --node worker-01 ../data/events.csv events-v1.csv
tarmac resource promote <job_id> checkpoints/best.pt base-ckpt.pt
tarmac resource add --node worker-01 imagenet /datasets/imagenet
tarmac resource add --node worker-01 --shared bert /models/bert
```

写入默认针对当前项目。用 `--project NAME` 或 `--shared` 可指定其他项目或节点共享区。资源命令根据当前目录确定项目，任务则使用自己的工作目录。两者都优先读取 `.tarmac.toml` 的 `project`，未设置时使用目录名。建议设置固定名称，如 `project = "vision-train"`，方便目录改名后继续使用原有资源。

**新建缓存**时，在以下目录中按版本写入。两个 SDK 变量都是 `pathlib.Path`，缺少对应环境变量时为 `None`。准备和使用缓存的任务都应指定同一个节点，并设置[任务依赖](jobs.zh-CN.md#提交有依赖关系的任务)，等写完后再读取。

| 范围 | 环境变量 | Python |
| --- | --- | --- |
| 项目资源 | `TARMAC_PROJECT_RESOURCES_DIR` | `resources.project_dir` |
| 节点共享 | `TARMAC_RESOURCES_DIR` | `resources.shared_dir` |

## 管理文件和登记

**托管文件**可在已连接的节点上浏览、下载或删除。上传不会覆盖已有文件。迁移存储时，先暂停节点派发，等任务结束后手动搬移资源目录，保留 `projects/` 和 `shared/` 结构，再修改节点高级设置里的「资源目录」。直连节点只能填相对路径。

**登记路径**在节点离线时也可管理。登记时只保存路径，不检查或复制源文件。登记不会改变原文件所在目录的清理规则，请避开任务输出和会重置的工作区。

```sh
tarmac resource ls --node worker-01 --external --all
tarmac resource add --node worker-01 --replace imagenet /new/path
```

「取消登记」或 `tarmac resource unlink --node worker-01 imagenet` 只移除引用，源文件保留。**删除源文件不可撤销**，需要单独确认，仅支持在线的本机或 SSH Linux 节点。文件与其他登记路径重叠、位于托管目录中或相关任务正在执行时，系统会阻止删除。

## 查看存储占用

在「资源」页选择节点，点击顶部卡片的「计算」或「重新计算」，随时可以取消。展开「明细」可切换到控制端。节点页显示整个磁盘分区的用量，这张卡片只统计 Tarmac 管理的文件。查看结果时请留意上次成功扫描的时间，控制端重启后会清空缓存。按大小排序并逐级展开项目和批次，即可找到占用较多的任务。

- **控制端**统计本地任务日志（含重试日志）和收集的产物。
- **节点**统计任务输出、项目和节点共享的托管资源。多次重试共用的输出目录只计一次。
- **扫描引用路径**仅在本机和 SSH 节点上勾选后生效，直连节点不支持。重叠登记会跳过，引用路径的大小单列，不计入合计。

扫描不会删除文件。统计值为普通文件的逻辑大小之和，不含数据库和代码工作区等。存在硬链接时，统计值可能与磁盘实际占用不同。
