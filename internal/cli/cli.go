package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"runtime/debug"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/transport"
)

// Version is set at build time via -ldflags "-X github.com/ZiyuZ/Tarmac/internal/cli.Version=vX.Y.Z".
var Version = "dev"

func init() {
	if Version == "dev" {
		if info, ok := debug.ReadBuildInfo(); ok {
			Version = resolveBuildVersion(Version, info)
		}
	}
}

func resolveBuildVersion(current string, info *debug.BuildInfo) string {
	if current != "" && current != "dev" {
		return current
	}
	if info == nil {
		return "dev"
	}
	if v := info.Main.Version; v != "" && v != "(devel)" {
		return v
	}
	var rev string
	var dirty bool
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if rev == "" {
		return "dev"
	}
	if len(rev) > 7 {
		rev = rev[:7]
	}
	if dirty {
		return "dev-" + rev + "-dirty"
	}
	return "dev-" + rev
}

// Run executes the tarmac CLI with the given arguments and returns an exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	cleanupOldExecutable()
	var globalAddr string
	for len(args) > 0 {
		switch {
		case args[0] == "--address" || args[0] == "-address" || args[0] == "-a":
			if len(args) < 2 {
				fmt.Fprintln(stderr, "error: --address requires a value")
				return 1
			}
			globalAddr = args[1]
			args = args[2:]
		case strings.HasPrefix(args[0], "--address="):
			globalAddr = strings.TrimPrefix(args[0], "--address=")
			args = args[1:]
		case strings.HasPrefix(args[0], "-address="):
			globalAddr = strings.TrimPrefix(args[0], "-address=")
			args = args[1:]
		case strings.HasPrefix(args[0], "-a="):
			globalAddr = strings.TrimPrefix(args[0], "-a=")
			args = args[1:]
		default:
			goto parsedGlobal
		}
	}

parsedGlobal:
	if len(args) == 0 {
		printUsage(stderr)
		return 1
	}

	sub := args[0]
	rest := args[1:]
	if globalAddr != "" && sub != "server" && sub != "worker" && sub != "service" && sub != "__askpass" && sub != "update" && sub != "skill" && sub != "python" && sub != "-h" && sub != "--help" && sub != "help" && sub != "version" && sub != "--version" && sub != "-v" {
		if sub == "node" || sub == "resource" || sub == "notifier" {
			if len(rest) >= 1 && rest[0] != "-h" && rest[0] != "--help" && rest[0] != "help" {
				rest = append([]string{rest[0], "--address", globalAddr}, rest[1:]...)
			}
		} else {
			rest = append([]string{"--address", globalAddr}, rest...)
		}
	}

	var err error
	switch sub {
	case "server":
		err = cmdServer(rest, stdout, stderr)
	case "worker":
		err = cmdWorker(rest, stdout, stderr)
	case "__askpass":
		err = transport.RunAskpass(stdout)
	case "run":
		err = cmdRun(rest, stdout, stderr)
	case "submit":
		err = cmdSubmit(rest, stdout, stderr)
	case "export":
		err = cmdExport(rest, stdout, stderr)
	case "status":
		err = cmdStatus(rest, stdout, stderr)
	case "result", "compare", "diagnose":
		err = cmdResults(sub, rest, stdout, stderr)
	case "show":
		err = cmdShow(rest, stdout, stderr)
	case "settings":
		err = cmdSettings(rest, stdout, stderr)
	case "edit":
		err = cmdEdit(rest, stdout, stderr)
	case "history":
		err = cmdHistory(rest, stdout, stderr)
	case "logs":
		err = cmdLogs(rest, stdout, stderr)
	case "pull":
		err = cmdPull(rest, stdout, stderr)
	case "cancel":
		err = cmdCancel(rest, stdout, stderr)
	case "requeue":
		err = cmdRequeue(rest, stdout, stderr)
	case "restart":
		err = cmdRestart(rest, stdout, stderr)
	case "retry":
		err = cmdRetry(rest, stdout, stderr)
	case "reorder":
		err = cmdReorder(rest, stdout, stderr)
	case "pause", "resume", "archive", "unarchive":
		err = cmdBatchAction(sub, rest, stdout, stderr)
	case "purge":
		err = cmdPurge(rest, stdout, stderr)
	case "node":
		err = cmdNode(rest, stdout, stderr)
	case "notifier":
		err = cmdNotifier(rest, stdout, stderr)
	case "resource":
		err = cmdResource(rest, stdout, stderr)
	case "service":
		err = cmdService(rest, stdout, stderr)
	case "python":
		err = cmdPython(rest, stdout)
	case "skill":
		err = cmdSkill(rest, stdout, stderr)
	case "update":
		err = cmdUpdate(rest, stdout, stderr)
	case "version", "--version", "-v":
		fmt.Fprintf(stdout, "tarmac %s\n", Version)
		return 0
	case "-h", "--help":
		printUsage(stdout)
		return 0
	case "help":
		if len(rest) > 0 {
			return Run(append(rest, "-h"), stdout, stderr)
		}
		printUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command: %s\n", sub)
		printUsage(stderr)
		return 1
	}

	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	return 0
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, `Tarmac - Self-hosted job queue and remote task runner

Usage:
  tarmac [global flags] <command> [flags]

Global Flags:
  -a, --address <url>  Controller URL (default http://127.0.0.1:7700)
  -v, --version        Print tarmac version
  -h, --help           Show help

Commands:
  server     Start the Tarmac Controller & Web UI
  worker     Start a Tarmac Worker HTTP server
  run        Submit a single job
  submit     Submit a batch of jobs from JSON/YAML
  export     Export a batch manifest as YAML or JSON
  status     Summarize the cluster or check one job or batch
  show       Show details for a job or batch
  edit       Edit a pending or failed job, or change batch settings (--batch)
  settings   Show controller settings or change the default retry limit
  history    Show job configuration revisions and their attempts
  result     Summarize a job or batch, including config, metrics and artifacts
  compare    Compare a batch or multiple jobs against a baseline
  diagnose   Inspect queue reasons, worker activity and recent errors
  logs       View logs, follow a job or list its executions
  pull       Download job artifacts or output files
  cancel     Cancel a queued or running job
  requeue    Stop an active job and return it to the queue (yield slot)
  restart    Stop a running job, sync latest code, and restart it immediately
  retry      Retry a finished job
  reorder    Move a queued job globally or within its batch, or move a whole batch
  pause      Pause new dispatches for a batch without interrupting running jobs
  resume     Resume dispatching queued jobs from a batch
  archive    Archive one batch or all completed batches (--completed)
  unarchive  Restore an archived batch
  purge      Permanently delete archived batches and their files (--dry-run to preview)
  node       Manage nodes or pause and resume dispatch on a node
  notifier   Install and check a shared notification channel
  resource   Manage project and shared files on a node
  service    Install, uninstall, restart, or inspect server/worker daemon
  python     Show the Python SDK source or vendor it into a project (see --help)
  skill      Print or install the bundled Agent Skill
  update     Check for and install the latest tarmac release
  version    Print tarmac version

Run 'tarmac <command> -h' for command flags, or 'tarmac skill' for the agent guide.`)
}
