# 复用数据集和缓存

[文档目录](README.md) · [任务与批次](jobs.zh-CN.md) · [English](resources.md)

资源保存在执行节点上，可以跨任务、跨批次复用。默认放在「项目资源」里，多个项目共用的文件放在「节点共享」里。资源只能手动删除，清理批次不会删除资源。

## 上传一次，多次使用

在项目目录下把本地 CSV 上传到 Linux 节点，再提交一个任务读取它。请替换示例中的节点名和源文件路径。建议将大文件放在项目同步范围之外，避免重复上传。

```sh
tarmac resource put --node worker-01 ../data/events.csv events-v1.csv
tarmac resource ls --node worker-01
tarmac run --node worker-01 -- 'wc -l "$TARMAC_PROJECT_RESOURCES_DIR/events-v1.csv"'
```

资源命令默认根据当前目录确定项目，任务则使用自己的工作目录。两者都优先读取 `.tarmac.toml` 的 `project`，未设置时使用目录名。建议为各项目设置固定且不同的名称，例如 `project = "vision-train"`，这样目录改名后仍能找到原来的资源。

| 范围 | CLI 选项 | 环境变量 | [Python SDK](reporting.zh-CN.md) |
| --- | --- | --- | --- |
| 项目资源 | 默认或 `--project NAME` | `TARMAC_PROJECT_RESOURCES_DIR` | `job.project_resources_dir` |
| 节点共享 | `--shared` | `TARMAC_RESOURCES_DIR` | `job.resources_dir` |

```python
import tarmac as job

if job.project_resources_dir is None:
    raise RuntimeError("在本地运行时请设置 TARMAC_PROJECT_RESOURCES_DIR")
data = job.project_resources_dir / "events-v1.csv"
```

SDK 读取到路径时返回 `pathlib.Path`，缺少对应环境变量时返回 `None`。如果缓存由任务生成，建议用版本号区分目录，并设置[任务依赖](jobs.zh-CN.md#提交有依赖关系的任务)，等缓存写完再读取。准备和使用缓存的任务都应指定同一个节点，Tarmac 不会跨节点复制资源。

## 管理文件

在「资源」页选择已连接的节点，可以浏览资源、新建文件夹、上传或下载单个文件，也可以确认后永久删除文件或目录。上传整个目录请用 `tarmac resource put`，上传不会覆盖已有资源。

在 `ls` 或 `projects` 后加 `--sizes` 可按需统计目录占用。

```sh
tarmac resource projects --node worker-01
tarmac resource ls --node worker-01 --shared
tarmac resource get --node worker-01 events-v1.csv ./copy.csv
```

迁移存储时，先暂停节点派发，等任务结束后手动搬移资源目录，保留其中的 `projects/` 和 `shared/` 结构，再修改节点高级设置里的「资源目录」。留空使用 Worker 默认的 `resources` 目录。直连节点只能填相对路径。确认资源列表无误后再恢复派发。
