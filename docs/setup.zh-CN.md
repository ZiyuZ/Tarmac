# 部署与升级

[文档目录](README.md) · [快速开始](../README.zh-CN.md) · [English](setup.md)

Linux 安装脚本会将可执行文件放到 `~/.local/bin`。如果终端找不到 `tarmac`，按安装脚本的提示设置 PATH。Windows 用户安装后请重新打开终端。

## 接入执行节点

在提交任务的机器上运行 `tarmac server`，打开[控制台](http://127.0.0.1:7700)的「节点」页面。本机节点直接在这台机器上执行命令。

- **SSH**。先为运行控制器的账户配置 SSH 密钥或 SSH Agent。添加 Linux 或 WSL2 主机，测试连接并启动节点。Tarmac 会部署 Worker 并维护隧道。请确认远端用户能运行项目所需的命令。
- **直连**。在可信网络的执行机器上安装 Tarmac，将下列命令中的地址和密码换成实际值后执行 `tarmac service install worker --listen <private-ip>:7701 --password <secret>`。在「节点」页面填写地址和注册密码。

控制器重启后会自动重连已启动的节点。暂停只影响调度，停止会关闭自动重连。

运行 `tarmac node ls -t` 查看节点 ID 和状态。需要控制器常驻时，先退出前台服务，再执行 `tarmac service install server`。

Linux 下，新生成的 systemd 控制器服务停止时会保留本机 Worker。已有服务可在重启前用原安装参数重新执行 `tarmac service install server`，更新服务配置。

## 验证连接

控制器默认监听 `127.0.0.1:7700`。CLI 依次使用命令行 `-a`、环境变量 `TARMAC_ADDRESS` 或默认地址。更换地址只改变请求的目的地，项目路径仍须由控制器读取。

请在空目录里验证连接，避免将当前目录的无关文件同步到远端。先查看节点列表，再将第三条命令中的 `worker-01` 换成在线节点的 ID。

```sh
tarmac status -t
tarmac node ls -t
tarmac run -t --node worker-01 -- "echo connected"
```

在控制台查看日志，出现 `connected` 后即可[提交项目任务](jobs.zh-CN.md)。如果一直排队，查看[排障指南](operations.zh-CN.md)。

## 从源码构建

准备 [go.mod](../go.mod) 指定的 Go 工具链、Node.js、pnpm 和 [just](https://github.com/casey/just)。具体测试版本见 [CI 配置](../.github/workflows/check.yml)。

```sh
git clone https://github.com/ZiyuZ/Tarmac.git
cd Tarmac
just build
./tarmac server
```

`just build` 和 `just install` 默认生成 `vX.Y.Z-dev+<提交号>` 开发版。已跟踪文件有未提交修改时，版本号会带上 `-dirty`。使用 `just dev-restart` 时，请将 `GOBIN` 设为服务实际使用的可执行文件所在目录。

在仓库根目录运行 `just check` 可以构建前端并测试 CLI、后端和 SDK。

## 升级

安装脚本和 `tarmac update` 只允许从 `vX.Y.Z` 正式版升级到更高的正式版。开发版请从源码重新构建。

默认数据库位于 `~/.local/share/tarmac/tarmac.db`。若设置了 `TARMAC_DATA_DIR`、`--data-dir` 或 `--db`，请按运行中服务的实际路径备份。使用 SQLite 在线备份，或停服后备份完整数据目录及单独存放的数据库。

Tarmac v0.17.0 会将 v19–v22 的数据库迁移至 v23，保存节点的磁盘监测路径和最低可用空间。升级前先备份数据库。

**升级至 v0.16.0** 时，控制器会将 v19、v20 数据库迁移到 v21。更早的数据库请先通过 v0.14.1 升级。迁移会删除保存的 SSH 密码，请提前为 SSH 节点配置密钥。回退时需要恢复升级前的数据库备份。

1. 运行 `tarmac update --check` 并阅读[发布说明](releases/README.md)。升级前检查运行中的任务和剩余重试次数，备份控制器数据库。
2. 运行 `tarmac update`。若控制器以后台服务运行，执行 `tarmac service restart server` 重启。
3. 用 `tarmac node ls -t` 检查重连状态。若使用 Agent，再执行 `tarmac skill install` 刷新指南。

升级 CLI 不会修改项目文件。使用[Python 上报](reporting.zh-CN.md)时，先确认目标 Worker 支持所需字段，再用 `tarmac python vendor --update <dir>` 更新项目中生成的 SDK。将 `<dir>` 换成 `tarmac.py` 所在目录。对照 `tarmac python --help` 检查调用方式，提交前先在本地运行脚本。

Worker 协议号独立于程序版本。协议号相同的控制器和 Worker 可以跨版本连接。

- **托管节点（本机和 SSH）**。更新构建版本或从协议 3 升级到协议 4 时，控制器暂停向该节点派发新任务，等已有任务完成并收齐结果后再替换 Worker。如果控制器无法核实旧进程身份，请等节点空闲后手动停止旧 Worker。
- **直连节点**。协议号不同或未声明时，请在节点主机上升级并重启 Worker。

`tarmac version` 显示本机可执行文件的版本，`GET /api/version` 返回正在运行的控制器版本。
