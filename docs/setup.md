# Setup and upgrades

[Documentation](README.md) · [Quick start](../README.md) · [简体中文](setup.zh-CN.md)

The Linux installer places `tarmac` in `~/.local/bin`. If your shell cannot find it, follow the installer's PATH instructions. On Windows, open a new terminal after installation.

## Connect a worker

Start `tarmac server` on the machine where you submit jobs. Open [the dashboard](http://127.0.0.1:7700) and select **Nodes**. The local worker runs commands on that same machine.

- **SSH**. Set up an SSH key or agent for the controller account. Add a Linux or WSL2 host, test the connection and start the node. Tarmac deploys the worker and manages the tunnel. Check that the remote user can run your project commands.
- **Direct**. On a trusted network, install Tarmac on the worker host. Run `tarmac service install worker --listen <private-ip>:7701 --password <secret>` with your own values. Add the address and enrollment password under **Nodes**.

Use `tarmac node ls -t` to check node IDs and availability. To keep the controller running in the background, stop the foreground server and run `tarmac service install server`.

The controller reconnects started nodes after a restart. Pausing only suspends scheduling. Stopping a node turns off automatic reconnection.

On Linux, the generated systemd controller unit leaves local workers running when the service stops. To refresh an existing unit, rerun `tarmac service install server` with your original options before restarting.

## Verify connectivity

The controller listens on `127.0.0.1:7700` by default. The CLI uses `-a`, then `TARMAC_ADDRESS`, then the default. Changing the address directs requests to another controller. That controller still needs access to the project path.

Run this check from an empty directory to avoid syncing unrelated files. List the nodes first, then replace `worker-01` in the third command with an online node ID.

```sh
tarmac status -t
tarmac node ls -t
tarmac run -t --node worker-01 -- "echo connected"
```

Once the dashboard logs show `connected`, [submit a project job](jobs.md). If it stays queued, see [troubleshooting](operations.md).

## Build from source

Use the Go toolchain specified by [go.mod](../go.mod), Node.js, pnpm and [just](https://github.com/casey/just). The [CI workflow](../.github/workflows/check.yml) lists the tested versions.

```sh
git clone https://github.com/ZiyuZ/Tarmac.git
cd Tarmac
just build
./tarmac server
```

Source builds from `just build` and `just install` use `vX.Y.Z-dev+<commit>` with a `-dirty` suffix for uncommitted tracked changes. For `just dev-restart`, set `GOBIN` to the directory containing the executable used by your service.

Run `just check` from the checkout to build the dashboard and test the CLI, backend and SDK.

## Upgrade

The installers and `tarmac update` only upgrade from one `vX.Y.Z` release to a newer release. Rebuild development versions from source.

The default database is `~/.local/share/tarmac/tarmac.db`. Check the running service for `TARMAC_DATA_DIR`, `--data-dir` or `--db` overrides. Use a SQLite online backup or stop the controller and back up the complete data directory and any external database.

The source build migrates schema v19–v22 to v23 to store monitored disk paths and free space thresholds per node. Back up the database before upgrading.

**Upgrading to v0.16.0** requires schema v19 or v20 for migration to v21. Upgrade older databases through v0.14.1 first. Configure key-based access for SSH nodes before the migration removes saved SSH passwords. To roll back, restore the pre-upgrade database.

1. Run `tarmac update --check` and read the [release notes](releases/README.md). Check active jobs and their retry limits, then back up the controller database.
2. Run `tarmac update`. Restart the controller with `tarmac service restart server` if it runs as a service.
3. Check reconnections with `tarmac node ls -t`. If you use an agent, refresh its guide with `tarmac skill install`.

Updating the CLI leaves project files untouched. For [Python reporting](reporting.md), check that the target worker supports the new fields, then run `tarmac python vendor --update <dir>` in each project that uses a generated SDK. Replace `<dir>` with the directory containing `tarmac.py`. Check the calls against `tarmac python --help` and run the script locally before submitting.

The worker protocol has its own version number. Different Tarmac releases can connect when their protocol numbers match.

- **Managed workers (local and SSH)**. During a build update or the transition from protocol 3 to 4, the controller stops sending new jobs and collects outstanding results before replacing the worker. If the controller cannot verify the old process, stop it manually once idle.
- **Direct workers**. If the protocol differs or is missing, upgrade and restart the worker on its host.

Check the local executable with `tarmac version` and the running controller with `GET /api/version`.
