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
  tarmac resource ls       --node ID [scope] [--sizes] [--query TEXT] [--paths] [path]
  tarmac resource put      --node ID [scope] <local_file_or_dir> [path]
  tarmac resource get      --node ID [scope] <path> [local_dest]
  tarmac resource mkdir    --node ID [scope] [path]
  tarmac resource rm       --node ID [scope] --yes <path>

External registrations:
  tarmac resource add      --node ID [scope] [--replace] NAME /absolute/node/path
  tarmac resource unlink   --node ID [scope] NAME
  tarmac resource ls       --node ID --external [scope | --all] [--query TEXT] [--paths]

Scope defaults to the current project. Use --project NAME or --shared to override.
Managed paths are relative to the scope. Omit the path for mkdir to create a
project. Transfers keep the source name by default and never overwrite a
destination. Uploads reject symlinks. External registrations refer to existing
node paths. Unlinking leaves files in place. Use -t for text output.`

func cmdResource(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New(resourceUsage)
	}
	action := args[0]
	switch action {
	case "-h", "--help", "help":
		fmt.Fprintln(stdout, resourceUsage)
		return nil
	case "ls", "projects", "put", "get", "mkdir", "rm", "add", "unlink":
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
	var shared, yes, sizes, external, all, replace bool
	out := resourceOutput{w: stdout}
	fs.StringVar(&address, "address", "", "Controller URL")
	fs.StringVar(&address, "a", "", "Shorthand for --address")
	fs.StringVar(&node, "node", "", "Target node ID (required)")
	fs.BoolVar(&out.text, "text", false, "Human-readable text output")
	fs.BoolVar(&out.text, "t", false, "Shorthand for --text")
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
	switch action {
	case "ls":
		fs.BoolVar(&external, "external", false, "List registered external paths instead of managed files")
		fs.BoolVar(&all, "all", false, "List external registrations across all projects and shared resources")
		fs.StringVar(&out.query, "query", "", "Match part of a name or node path, ignoring case")
		fs.BoolVar(&out.paths, "paths", false, "Return a JSON object mapping names to absolute node paths in one scope")
	case "add":
		fs.BoolVar(&replace, "replace", false, "Update an existing registration with the same name in this scope")
	case "rm":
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
	if all && (!external || shared || project != "" || out.paths) {
		return errors.New("--all requires --external and cannot be combined with --project, --shared, or --paths")
	}
	if external && (sizes || fs.NArg() != 0) {
		return errors.New("--external lists registrations and does not accept --sizes or a directory")
	}
	if out.paths && out.text {
		return errors.New("--paths outputs JSON and cannot be combined with --text")
	}
	if action != "projects" && !shared && !all && project == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		project = syncer.ResolveProjectName(cwd)
	}

	client := newAPIClient(address)
	base := "/api/nodes/" + url.PathEscape(node) + "/resources"
	if external || action == "add" || action == "unlink" {
		return client.runExternalResource(action, base+"/external", project, fs.Args(), all, replace, out)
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

	if remote != "" {
		q.Set("path", remote)
	}
	return client.runResource(action, base+"?", q, local, out)
}

func (client *apiClient) runResource(action, base string, q url.Values, local string, out resourceOutput) error {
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
		if err == nil {
			return writeResourceList(out, listing.Entries, raw,
				func(e model.ResourceEntry) (string, string) { return e.Name, e.Path },
				func(entries []model.ResourceEntry) error { return printResources(out.w, entries, q.Has("sizes")) })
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
		if out.text {
			_, err = fmt.Fprintln(out.w, "Downloaded", local)
			return err
		}
		return json.NewEncoder(out.w).Encode(map[string]any{"ok": true, "path": local})
	}
	if err != nil {
		return err
	}
	return out.writeResult(result, remote, raw)
}

func printResources(w io.Writer, entries []model.ResourceEntry, sizes bool) error {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tSIZE\tMODIFIED")
	for _, entry := range entries {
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

type resourceOutput struct {
	w           io.Writer
	text, paths bool
	query       string
}

func (out resourceOutput) writeResult(verb, name string, raw []byte) error {
	if out.text {
		_, err := fmt.Fprintln(out.w, verb, name)
		return err
	}
	_, err := fmt.Fprintln(out.w, strings.TrimSpace(string(raw)))
	return err
}

func writeResourceList[T any](out resourceOutput, entries []T, raw []byte,
	fields func(T) (name, path string), table func([]T) error) error {
	if !out.paths && out.query == "" {
		if out.text {
			return table(entries)
		}
		_, err := fmt.Fprintln(out.w, strings.TrimSpace(string(raw)))
		return err
	}
	query := strings.ToLower(out.query)
	matches := make([]T, 0)
	paths := make(map[string]string)
	for _, e := range entries {
		name, file := fields(e)
		if query != "" && !strings.Contains(strings.ToLower(name), query) && !strings.Contains(strings.ToLower(file), query) {
			continue
		}
		if out.paths {
			if file == "" || paths[name] != "" {
				return fmt.Errorf("missing or ambiguous node path for %q", name)
			}
			paths[name] = file
		} else {
			matches = append(matches, e)
		}
	}
	if out.paths {
		return json.NewEncoder(out.w).Encode(paths)
	}
	if out.text {
		return table(matches)
	}
	return json.NewEncoder(out.w).Encode(map[string]any{"entries": matches})
}
