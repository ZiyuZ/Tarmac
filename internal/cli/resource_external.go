package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"text/tabwriter"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func (c *apiClient) runExternalResource(action, endpoint, project string, args []string, all, replace bool, out resourceOutput) error {
	if action == "add" && len(args) != 2 || action == "unlink" && len(args) != 1 {
		return errors.New(resourceUsage)
	}
	entry := model.ExternalResource{Project: project}
	if action != "ls" {
		entry.Name = args[0]
		if !model.ValidExternalName(entry.Name) {
			return fmt.Errorf("invalid external resource name %q", entry.Name)
		}
	}
	if action == "add" {
		entry.Path = args[1]
		if !model.ValidExternalPath(entry.Path) {
			return fmt.Errorf("invalid absolute path on node %q", entry.Path)
		}
	}

	ctx := context.Background()
	if action == "ls" || action == "unlink" || replace {
		target := endpoint
		if !all {
			// An empty project is the shared scope. Omitting the parameter lists all scopes.
			target += "?project=" + url.QueryEscape(project)
		}
		var list struct {
			Entries []model.ExternalResource `json:"entries"`
		}
		_, raw, err := c.doJSON(ctx, http.MethodGet, target, nil, &list)
		if err != nil {
			return err
		}
		if action == "ls" {
			return writeResourceList(out, list.Entries, raw,
				func(e model.ExternalResource) (string, string) { return e.Name, e.Path },
				func(entries []model.ExternalResource) error { return printExternalResources(out.w, entries) })
		}
		for _, existing := range list.Entries {
			if existing.Project == project && existing.Name == entry.Name {
				entry.Token = existing.Token
				break
			}
		}
		if entry.Token == "" {
			return fmt.Errorf("no current registration for %q in this scope", entry.Name)
		}
	}

	var body any = entry
	method, result := http.MethodPut, "Registered"
	if action == "unlink" {
		method, result = http.MethodDelete, "Unlinked"
		body = map[string]string{"project": project, "name": entry.Name, "token": entry.Token}
	}
	_, raw, err := c.doJSON(ctx, method, endpoint, body, nil)
	if err != nil {
		return err
	}
	return out.writeResult(result, entry.Name, raw)
}

func printExternalResources(w io.Writer, entries []model.ExternalResource) error {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "SCOPE\tNAME\tNODE PATH")
	for _, e := range entries {
		scope := "shared"
		if e.Project != "" {
			scope = "project/" + e.Project
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\n", scope, e.Name, e.Path)
	}
	return tw.Flush()
}
