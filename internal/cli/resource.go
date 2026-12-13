package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/syncer"
)

const resourceUsage = `Usage:
  tarmac resource projects --node ID [--sizes]
  tarmac resource ls       --node ID [scope] [--sizes] [path]
  tarmac resource put      --node ID [scope] <local_file_or_dir> [path]
  tarmac resource get      --node ID [scope] <path> [local_dest]
  tarmac resource mkdir    --node ID [scope] [path]
  tarmac resource rm       --node ID [scope] --yes <path>

Scope defaults to the current project. Use --project NAME or --shared to override.
Paths on the node are relative to the selected scope. Omit the path for mkdir
to create a project. Transfers keep the source name by default and never
overwrite a destination. Uploads reject symlinks. Use -t for text output.`

func cmdResource(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New(resourceUsage)
	}
	action := args[0]
	switch action {
	case "-h", "--help", "help":
		fmt.Fprintln(stdout, resourceUsage)
		return nil
	case "ls", "projects", "put", "get", "mkdir", "rm":
	default:
		return fmt.Errorf("unknown resource subcommand: %s", action)
	}
	fs := flag.NewFlagSet("resource "+action, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprintln(stderr, resourceUsage)
		fs.PrintDefaults()
	}
	var address, node, project string
	var text, shared, yes, sizes bool
	fs.StringVar(&address, "address", "", "Controller URL")
	fs.StringVar(&address, "a", "", "Shorthand for --address")
	fs.StringVar(&node, "node", "", "Target node ID (required)")
	fs.BoolVar(&text, "text", false, "Human-readable text output")
	fs.BoolVar(&text, "t", false, "Shorthand for --text")
	if action != "projects" {
		fs.Func("project", "Project name (defaults to the current project)", func(name string) error {
			if !model.ValidProjectName(name) {
				return fmt.Errorf("invalid project name %q", name)
			}
			project = name
			return nil
		})
		fs.BoolVar(&shared, "shared", false, "Use the node's shared resources")
	}
	if action == "ls" || action == "projects" {
		fs.BoolVar(&sizes, "sizes", false, "Calculate recursive directory sizes")
	}
	if action == "rm" {
		fs.BoolVar(&yes, "yes", false, "Confirm permanent removal of the file or directory and its contents")
	}
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if strings.TrimSpace(node) == "" {
		return fmt.Errorf("--node is required")
	}
	if shared && project != "" {
		return fmt.Errorf("--project and --shared cannot be combined")
	}
	q := url.Values{}
	if sizes {
		q.Set("sizes", "1")
	}
	switch {
	case action == "projects":
		q.Set("scope", "projects")
	case shared:
		q.Set("scope", "shared")
	default:
		if project == "" {
			cwd, err := os.Getwd()
			if err != nil {
				return err
			}
			project = syncer.ResolveProjectName(cwd)
		}
		q.Set("scope", "project")
		q.Set("project", project)
	}

	n := fs.NArg()
	switch {
	case action == "rm" && (n != 1 || !yes):
		return errors.New("usage: tarmac resource rm --node ID [--project NAME|--shared] --yes <path>")
	case action == "projects" && n != 0,
		action == "ls" && n > 1,
		action == "mkdir" && (n > 1 || shared && n == 0),
		(action == "put" || action == "get") && (n < 1 || n > 2 || fs.Arg(0) == "" || n == 2 && fs.Arg(1) == ""):
		return errors.New(resourceUsage)
	}
	remote := fs.Arg(0)
	local := fs.Arg(1)
	if action == "put" {
		var err error
		local, err = filepath.Abs(fs.Arg(0))
		if err != nil {
			return err
		}
		remote = fs.Arg(1)
		if n == 1 {
			remote = filepath.Base(local)
		}
	}
	if n > 0 && !model.ValidResourcePath(remote) {
		return fmt.Errorf("invalid relative resource path %q", remote)
	}

	base := "/api/nodes/" + url.PathEscape(node) + "/resources?"
	if remote != "" {
		q.Set("path", remote)
	}
	return newAPIClient(address).runResource(action, base, q, local, text, stdout)
}

func (client *apiClient) runResource(action, base string, q url.Values, local string, text bool, stdout io.Writer) error {
	remote := q.Get("path")
	ctx := context.Background()
	if q.Has("sizes") || action == "rm" {
		// A recursive scan or removal may exceed the JSON client's timeout.
		client.http.Timeout = 0
	}
	var raw []byte
	var err error
	var result string
	switch action {
	case "projects", "ls":
		var listing model.ResourceList
		_, raw, err = client.doJSON(ctx, http.MethodGet, base+q.Encode(), nil, &listing)
		if err == nil && text {
			return printResources(stdout, listing, q.Has("sizes"))
		}
	case "mkdir":
		result = "Created"
		q.Set("mkdir", "1")
		_, raw, err = client.doJSON(ctx, http.MethodPut, base+q.Encode(), nil, nil)
		if remote == "" {
			remote = q.Get("project")
		}
	case "rm":
		result = "Removed"
		parent, name := path.Split(remote)
		q.Set("path", strings.TrimSuffix(parent, "/"))
		var listing model.ResourceList
		if _, _, err := client.doJSON(ctx, http.MethodGet, base+q.Encode(), nil, &listing); err != nil {
			return err
		}
		for _, entry := range listing.Entries {
			if entry.Name == name {
				q.Set("token", entry.Token)
				break
			}
		}
		if q.Get("token") == "" {
			return fmt.Errorf("no deletion token for %q", remote)
		}
		q.Set("path", remote)
		_, raw, err = client.doJSON(ctx, http.MethodDelete, base+q.Encode(), nil, nil)
	case "put":
		result = "Uploaded"
		raw, err = client.putResource(base, q, local)
	case "get":
		q.Set("download", "1")
		if local == "" {
			local = path.Base(remote)
		} else if st, e := os.Stat(local); e == nil && st.IsDir() {
			local = filepath.Join(local, path.Base(remote))
		}
		if err := client.getResource(base+q.Encode(), local); err != nil {
			return err
		}
		if text {
			_, err = fmt.Fprintln(stdout, "Downloaded", local)
			return err
		}
		return json.NewEncoder(stdout).Encode(map[string]any{"ok": true, "path": local})
	}
	if err != nil {
		return err
	}
	if text {
		_, err = fmt.Fprintln(stdout, result, remote)
	} else {
		_, err = fmt.Fprintln(stdout, strings.TrimSpace(string(raw)))
	}
	return err
}

func printResources(w io.Writer, list model.ResourceList, sizes bool) error {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tSIZE\tMODIFIED")
	for _, entry := range list.Entries {
		name, size := entry.Name, formatBytes(entry.Size)
		if entry.IsDir {
			name += "/"
			if !sizes {
				size = "-"
			}
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\n", name, size, time.Unix(entry.ModTime, 0).Format(time.DateTime))
	}
	return tw.Flush()
}
