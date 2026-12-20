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
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/syncer"
)

const resourceUsage = `Usage:
  tarmac resource ls       --node ID [scope] [--sizes] [--query TEXT] [--paths] [path]
  tarmac resource path     --node ID [scope] [-t] NAME
  tarmac resource projects --node ID [--sizes]

Managed files:
  tarmac resource put      --node ID [scope] <local_file_or_dir> [path]
  tarmac resource promote  [scope] <job_id> <job_output_subpath> [name]
  tarmac resource get      --node ID [scope] <path> [local_dest]
  tarmac resource mkdir    --node ID [scope] [path]
  tarmac resource rm       --node ID [scope] --yes <path>

Path references:
  tarmac resource add      --node ID [scope] [--replace] NAME /absolute/node/path
  tarmac resource unlink   --node ID [scope] NAME
  tarmac resource ls       --node ID --external [scope | --all] [--query TEXT] [--paths]

Root ls and path resolve managed files and references visible to the current
project. Project names take precedence over shared names. Use --project NAME to select another project
or --shared to see only shared names. Use path -t to print the node path alone.

Directory browsing and file operations use a single scope. Omit the path for
mkdir to create a project. Transfers keep the source name by default and reject
overwrites and symlinks. Use ls --external --all to list registrations across
all scopes, even offline. Unlinking leaves files in place.`

func cmdResource(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New(resourceUsage)
	}
	action := args[0]
	switch action {
	case "-h", "--help", "help":
		fmt.Fprintln(stdout, resourceUsage)
		return nil
	case "ls", "path", "projects", "put", "promote", "get", "mkdir", "rm", "add", "unlink":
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
	if action != "promote" {
		fs.StringVar(&node, "node", "", "Target node ID (required)")
	}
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
		fs.BoolVar(&external, "external", false, "List registrations only, even if the node is offline")
		fs.BoolVar(&all, "all", false, "List external registrations across all projects and shared resources")
		fs.StringVar(&out.query, "query", "", "Match part of a name or node path, ignoring case")
		fs.BoolVar(&out.paths, "paths", false, "Return a JSON object mapping names to absolute node paths")
	case "add":
		fs.BoolVar(&replace, "replace", false, "Update an existing registration with the same name in this scope")
	case "rm":
		fs.BoolVar(&yes, "yes", false, "Confirm permanent removal of the file or directory and its contents")
	}
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if action != "promote" && strings.TrimSpace(node) == "" {
		return fmt.Errorf("--node is required")
	}
	if shared && project != "" {
		return fmt.Errorf("--project and --shared cannot be combined")
	}
	if action == "promote" {
		return runPromoteResource(newAPIClient(address), project, shared, fs.Args(), out)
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
	if action == "path" && (fs.NArg() != 1 || !model.ValidExternalName(fs.Arg(0))) {
		return errors.New("usage: tarmac resource path --node ID [--project NAME|--shared] [-t] NAME (one top-level name)")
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
	if action == "path" || (action == "ls" && fs.NArg() == 0) {
		return client.resolveResource(base+"/resolve", project, fs.Arg(0), sizes, out)
	}

	remote, local, err := resolveResourcePaths(action, fs.Args(), shared, yes)
	if err != nil {
		return err
	}
	q := resourceScopeQuery(action, project, shared, sizes, remote)
	return client.runResource(action, base+"?", q, local, out)
}

func runPromoteResource(client *apiClient, project string, shared bool, args []string, out resourceOutput) error {
	if len(args) < 2 || len(args) > 3 || strings.TrimSpace(args[0]) == "" || strings.TrimSpace(args[1]) == "" || (len(args) == 3 && strings.TrimSpace(args[2]) == "") {
		return errors.New("usage: tarmac resource promote [--project NAME|--shared] [-t] <job_id> <job_output_subpath> [name]")
	}
	scope := "project"
	if shared {
		scope = "shared"
	}
	dest := ""
	if len(args) == 3 {
		dest = args[2]
	}
	var result model.PromoteResourceResponse
	payload := map[string]string{
		"source_path": args[1],
		"dest_path":   dest,
		"scope":       scope,
		"project":     project,
	}
	if _, _, err := client.doJSON(context.Background(), http.MethodPost, "/api/jobs/"+url.PathEscape(args[0])+"/promote-resource", payload, &result); err != nil {
		return err
	}
	if out.text {
		targetScope := result.Scope
		if result.Project != "" {
			targetScope = "project:" + result.Project
		}
		_, err := fmt.Fprintf(out.w, "Promoted %s:%s -> %s (%s): %s (%d bytes)\n", args[0], args[1], result.Node, targetScope, result.Name, result.SizeBytes)
		return err
	}
	return json.NewEncoder(out.w).Encode(result)
}

func resourceScopeQuery(action, project string, shared, sizes bool, remote string) url.Values {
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
	if remote != "" {
		q.Set("path", remote)
	}
	return q
}

func resolveResourcePaths(action string, args []string, shared, yes bool) (remote, local string, err error) {
	n := len(args)
	arg := func(i int) string {
		if i < n {
			return args[i]
		}
		return ""
	}
	switch {
	case action == "rm" && (n != 1 || !yes):
		return "", "", errors.New("usage: tarmac resource rm --node ID [--project NAME|--shared] --yes <path>")
	case action == "projects" && n != 0,
		action == "ls" && n > 1,
		action == "mkdir" && (n > 1 || shared && n == 0),
		(action == "put" || action == "get") && (n < 1 || n > 2 || arg(0) == "" || (n == 2 && arg(1) == "")):
		return "", "", errors.New(resourceUsage)
	}
	remote, local = arg(0), arg(1)
	if action == "put" {
		local, err = filepath.Abs(arg(0))
		if err != nil {
			return "", "", err
		}
		remote = arg(1)
		if n == 1 {
			remote = filepath.Base(local)
		}
	}
	if n > 0 && !model.ValidResourcePath(remote) {
		return "", "", fmt.Errorf("invalid relative resource path %q", remote)
	}
	return remote, local, nil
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
		if err == nil && action == "projects" {
			// A project can consist entirely of references with no directory
			// on the node. Leave path, size and modification time unset for it.
			var refs struct {
				Entries []model.ExternalResource `json:"entries"`
			}
			_, _, err = client.doJSON(ctx, http.MethodGet, strings.TrimSuffix(base, "?")+"/external", nil, &refs)
			if err != nil {
				return err
			}
			known := map[string]bool{}
			for _, entry := range listing.Entries {
				known[entry.Name] = true
			}
			for _, ref := range refs.Entries {
				if ref.Project != "" && !known[ref.Project] {
					known[ref.Project] = true
					listing.Entries = append(listing.Entries, model.ResourceEntry{Name: ref.Project, IsDir: true})
				}
			}
			sort.Slice(listing.Entries, func(i, j int) bool { return listing.Entries[i].Name < listing.Entries[j].Name })
			raw, err = json.Marshal(listing)
		}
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

func managedResourceLabel(entry model.ResourceEntry, sizes bool) (name, size string) {
	name, size = entry.Name, formatBytes(entry.Size)
	if entry.IsDir {
		name += "/"
		if !sizes {
			size = "-"
		}
	}
	return name, size
}

func printResources(w io.Writer, entries []model.ResourceEntry, sizes bool) error {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tSIZE\tMODIFIED")
	for _, entry := range entries {
		name, size := managedResourceLabel(entry, sizes)
		modified := time.Unix(entry.ModTime, 0).Format(time.DateTime)
		if entry.Path == "" && entry.ModTime == 0 && entry.IsDir {
			size, modified = "-", "-"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\n", name, size, modified)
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
