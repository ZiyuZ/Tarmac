package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"text/tabwriter"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func cmdNode(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: tarmac node <list|add|start|stop|pause|resume|default|rm> [flags]")
	}
	sub := args[0]
	rest := args[1:]

	switch sub {
	case "-h", "--help", "help":
		fmt.Fprintln(stdout, `Usage:
  tarmac node <subcommand> [flags]

Subcommands:
  list (ls)  List configured nodes
  add        Add a local or SSH node
  start      Start a node worker
  stop       Stop a node worker
  pause      Pause job dispatch on a node
  resume     Resume job dispatch on a node
  default    Set a node as the default node
  rm         Delete a node`)
		return nil
	case "list", "ls":
		fs := flag.NewFlagSet("node list", flag.ContinueOnError)
		fs.SetOutput(stderr)
		address := fs.String("address", "", "Controller URL")
		fs.StringVar(address, "a", "", "Shorthand for --address")
		textOut := fs.Bool("text", false, "Human-readable text output (default: JSON)")
		fs.BoolVar(textOut, "t", false, "Shorthand for --text")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		client := newAPIClient(*address)
		var nodes []*model.Node
		_, raw, err := client.doJSON(context.Background(), http.MethodGet, "/api/nodes", nil, &nodes)
		if err != nil {
			return err
		}
		if !*textOut {
			fmt.Fprintln(stdout, string(raw))
			return nil
		}
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tKIND\tHOST\tSTATUS\tPAUSED\tDEFAULT")
		for _, n := range nodes {
			endpoint := n.SSHHost
			if n.Kind == model.NodeKindDirect {
				endpoint = n.WorkerURL
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%v\t%v\n", n.ID, n.Kind, endpoint, n.Status, n.Paused, n.IsDefault)
		}
		return tw.Flush()

	case "add":
		fs := flag.NewFlagSet("node add", flag.ContinueOnError)
		fs.SetOutput(stderr)
		address := fs.String("address", "", "Controller URL")
		fs.StringVar(address, "a", "", "Shorthand for --address")
		id := fs.String("id", "", "Node ID")
		kind := fs.String("kind", "ssh", "Node kind (local|ssh|direct)")
		fs.StringVar(kind, "k", "ssh", "Shorthand for --kind")
		workerURL := fs.String("url", "", "Direct worker URL (for --kind direct)")
		token := fs.String("token", "", "Direct worker bearer token")
		password := fs.String("password", "", "Direct worker enrollment password")
		rotateToken := fs.Bool("rotate-token", false, "Rotate token when enrolling with password")
		host := fs.String("host", "", "SSH host")
		user := fs.String("user", "", "SSH user")
		fs.StringVar(user, "u", "", "Shorthand for --user")
		port := fs.Int("port", 22, "SSH port")
		fs.IntVar(port, "p", 22, "Shorthand for --port")
		workRoot := fs.String("work-root", "", "Work root directory")
		resourceRoot := fs.String("resource-root", "", "Node resource directory (relative path required for direct nodes)")
		dataDir := fs.String("data-dir", "", "Worker data directory")
		fs.StringVar(dataDir, "d", "", "Shorthand for --data-dir")
		nvidiaSMI := fs.String("nvidia-smi", "nvidia-smi", "Path to nvidia-smi")
		priority := fs.Int("priority", 0, "Scheduling priority")
		isDefault := fs.Bool("default", false, "Set as default node")
		diskMin := fs.Int("disk-guard-min-free-gb", 0, "Minimum available disk space in GiB (0 inherits the global threshold)")
		var tags, diskPaths stringSliceFlag
		fs.Var(&diskPaths, "extra-disk-paths", "Additional disk paths on the worker (comma-separated)")
		fs.Var(&tags, "tags", "Comma-separated tags")
		textOut := fs.Bool("text", false, "Human-readable text output (default: JSON)")
		fs.BoolVar(textOut, "t", false, "Shorthand for --text")
		if err := fs.Parse(rest); err != nil {
			return err
		}
		wr := *workRoot
		dd := *dataDir
		if *kind != "direct" {
			if wr == "" {
				wr = "~/tarmac/workspaces"
			}
			if dd == "" {
				dd = "~/.local/share/tarmac"
			}
		}
		payload := map[string]any{
			"id":                     *id,
			"kind":                   *kind,
			"worker_url":             *workerURL,
			"token":                  *token,
			"password":               *password,
			"rotate_token":           *rotateToken,
			"ssh_host":               *host,
			"ssh_user":               *user,
			"ssh_port":               *port,
			"work_root":              wr,
			"resource_root":          *resourceRoot,
			"data_dir":               dd,
			"nvidia_smi":             *nvidiaSMI,
			"priority":               *priority,
			"is_default":             *isDefault,
			"tags":                   []string(tags),
			"extra_disk_paths":       []string(diskPaths),
			"disk_guard_min_free_gb": *diskMin,
		}
		client := newAPIClient(*address)
		_, raw, err := client.doJSON(context.Background(), http.MethodPost, "/api/nodes", payload, nil)
		if err != nil {
			return err
		}
		if *textOut {
			fmt.Fprintf(stdout, "Added node %s\n", *id)
			return nil
		}
		fmt.Fprintln(stdout, string(raw))
		return nil

	case "start", "stop", "pause", "resume", "default":
		fs := flag.NewFlagSet("node "+sub, flag.ContinueOnError)
		fs.SetOutput(stderr)
		address := fs.String("address", "", "Controller URL")
		fs.StringVar(address, "a", "", "Shorthand for --address")
		pos, err := parseFlagsInterleaved(fs, rest)
		if err != nil {
			return err
		}
		if len(pos) < 1 {
			return fmt.Errorf("usage: tarmac node %s <id>", sub)
		}
		id := pos[0]
		client := newAPIClient(*address)
		_, raw, err := client.doJSON(context.Background(), http.MethodPost, fmt.Sprintf("/api/nodes/%s/%s", url.PathEscape(id), sub), nil, nil)
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, string(raw))
		return nil

	case "rm", "delete":
		fs := flag.NewFlagSet("node rm", flag.ContinueOnError)
		fs.SetOutput(stderr)
		address := fs.String("address", "", "Controller URL")
		fs.StringVar(address, "a", "", "Shorthand for --address")
		pos, err := parseFlagsInterleaved(fs, rest)
		if err != nil {
			return err
		}
		if len(pos) != 1 {
			return fmt.Errorf("usage: tarmac node rm <id>")
		}
		id := pos[0]
		client := newAPIClient(*address)
		_, raw, err := client.doJSON(context.Background(), http.MethodDelete, fmt.Sprintf("/api/nodes/%s", url.PathEscape(id)), nil, nil)
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, string(raw))
		return nil

	default:
		return fmt.Errorf("unknown node subcommand: %s", sub)
	}
}
