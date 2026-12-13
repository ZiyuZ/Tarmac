# 部署与升级

[快速开始](../README.zh-CN.md) · [English](setup.md)

Linux 安装脚本会将可执行文件放到 `~/.local/bin`。如果终端找不到 `tarmac`，按安装脚本的提示设置 PATH。Windows 用户安装后请重新打开终端。

## 接入执行节点

在提交任务的机器上运行 `tarmac server`，打开[控制台](http://127.0.0.1:7700)的「节点」页面。本机节点直接在这台机器上执行命令。

- **SSH**。添加 Linux 或 WSL2 主机，测试连接并启动节点。Tarmac 会部署 Worker 并维护隧道。请确认远端用户能运行项目所需的命令。
- **直连**。在可信网络的执行机器上安装 Tarmac，将下列命令中的地址和密码换成实际值后执行 `tarmac service install worker --listen <private-ip>:7701 --password <secret>`。在「节点」页面填写地址和注册密码。

运行 `tarmac node ls -t` 查看节点 ID 和状态。需要控制器常驻时，先退出前台服务，再执行 `tarmac service install server`。

## 从源码构建

准备 [go.mod](../go.mod) 指定的 Go 工具链、Node.js、pnpm 和 [just](https://github.com/casey/just)。具体测试版本见 [CI 配置](../.github/workflows/check.yml)。

```sh
git clone https://github.com/ZiyuZ/Tarmac.git
cd Tarmac
just build
./tarmac server
```

在仓库根目录运行 `just check` 可以构建前端并测试 CLI、后端和 SDK。

## 升级

1. 运行 `tarmac update --check` 并阅读[发布说明](releases/)。升级前等运行中的任务结束，备份控制器数据库。
2. 运行 `tarmac update`，确保控制器和 Worker 使用相同版本。若控制器以后台服务运行，执行 `tarmac service restart server` 重启。
3. 用 `tarmac node start <node_id>` 启动托管的 SSH 节点。独立 Worker 在对应机器上更新。执行 `tarmac skill install` 刷新 Agent 指南。

`tarmac version` 显示本机可执行文件的版本，`GET /api/version` 返回正在运行的控制器版本。
