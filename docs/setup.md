# Setup and upgrades

[Quick start](../README.md) · [简体中文](setup.zh-CN.md)

The Linux installer places `tarmac` in `~/.local/bin`. If your shell cannot find it, follow the installer's PATH instructions. On Windows, open a new terminal after installation.

## Connect a worker

Start `tarmac server` on the machine where you submit jobs. Open [the dashboard](http://127.0.0.1:7700) and select **Nodes**. The local worker runs commands on that same machine.

- **SSH**. Add a Linux or WSL2 host, test the connection and start the node. Tarmac deploys the worker and manages the tunnel. Check that the remote user can run your project commands.
- **Direct**. On a trusted network, install Tarmac on the worker host. Run `tarmac service install worker --listen <private-ip>:7701 --password <secret>` with your own values. Add the address and enrollment password under **Nodes**.

Use `tarmac node ls -t` to check node IDs and availability. To keep the controller running in the background, stop the foreground server and run `tarmac service install server`.

The controller reconnects started nodes after a restart. Pausing only suspends scheduling. Stopping a node turns off automatic reconnection.

On Linux, the generated systemd controller unit leaves local workers running when the service stops. To refresh an existing unit, rerun `tarmac service install server` with your original options before restarting.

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

The installers and `tarmac update` only upgrade from one `vX.Y.Z` release to a newer release. Rebuild development versions from source.

1. Run `tarmac update --check` and read the [release notes](releases/). Check active jobs and their retry limits, then back up the controller database.
2. Run `tarmac update`. Restart the controller with `tarmac service restart server` if it runs as a service.
3. Check reconnections with `tarmac node ls -t`. Refresh the agent guide with `tarmac skill install`.

The worker protocol has its own version number. Different Tarmac releases can connect when their protocol numbers match.

- **Managed workers (local and SSH)**. When an update is needed and the protocol matches, the controller stops dispatching new jobs to that worker. It waits for the worker's running and queued jobs to finish and collects their results before restarting the worker. A different or missing protocol number triggers an immediate restart. Interrupted jobs follow their retry policy.
- **Direct workers**. If the protocol differs or is missing, upgrade and restart the worker on its host.

Check the local executable with `tarmac version` and the running controller with `GET /api/version`.
