# Setup and upgrades

[Quick start](../README.md) · [简体中文](setup.zh-CN.md)

The Linux installer places `tarmac` in `~/.local/bin`. If your shell cannot find it, follow the installer's PATH instructions. On Windows, open a new terminal after installation.

## Connect a worker

Start `tarmac server` on the machine where you submit jobs. Open [the dashboard](http://127.0.0.1:7700) and select **Nodes**. The local worker runs commands on that same machine.

- **SSH**. Add a Linux or WSL2 host, test the connection and start the node. Tarmac deploys the worker and manages the tunnel. Check that the remote user can run your project commands.
- **Direct**. On a trusted network, install Tarmac on the worker host. Run `tarmac service install worker --listen <private-ip>:7701 --password <secret>` with your own values. Add the address and enrollment password under **Nodes**.

Use `tarmac node ls -t` to check node IDs and availability. To keep the controller running in the background, stop the foreground server and run `tarmac service install server`.

## Build from source

Use the Go toolchain specified by [go.mod](../go.mod), Node.js, pnpm and [just](https://github.com/casey/just). The [CI workflow](../.github/workflows/check.yml) lists the tested versions.

```sh
git clone https://github.com/ZiyuZ/Tarmac.git
cd Tarmac
just build
./tarmac server
```

Run `just check` from the checkout to build the dashboard and test the CLI, backend and SDK.

## Upgrade

1. Run `tarmac update --check` and read the [release notes](releases/). Let active jobs finish and back up the controller database before upgrading.
2. Run `tarmac update`. Keep the controller and workers on the same version. Restart the controller with `tarmac service restart server` if it runs as a service.
3. Start managed SSH nodes with `tarmac node start <node_id>`. Update standalone workers on their hosts. Refresh the agent guide with `tarmac skill install`.

Check the local executable with `tarmac version` and the running controller with `GET /api/version`.
