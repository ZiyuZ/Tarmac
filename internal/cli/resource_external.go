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

func (c *apiClient) runExternalResource(action, endpoint, project string, args []string, all, _ bool, out resourceOutput) error {
	if action == "add" && len(args) != 2 || action == "unlink" && len(args) != 1 {
		return errors.New(resourceUsage)
	}
	ctx := context.Background()
	if action == "ls" {
		target := endpoint
		if !all {
			target += "?project=" + url.QueryEscape(project)
		}
		var list struct {
			Entries []model.ExternalResource `json:"entries"`
		}
		_, raw, err := c.doJSON(ctx, http.MethodGet, target, nil, &list)
		if err != nil {
			return err
		}
		return writeResourceList(out, list.Entries, raw,
			func(e model.ExternalResource) (string, string) { return e.Name, e.Path },
			func(entries []model.ExternalResource) error { return printExternalResources(out.w, entries) })
	}

	entry := model.ExternalResource{Project: project, Name: args[0]}
	if !model.ValidExternalName(entry.Name) {
		return fmt.Errorf("invalid external resource name %q", entry.Name)
	}
	method, result := http.MethodPut, "Registered"
	var body any = entry
	if action == "add" {
		entry.Path = args[1]
		if !model.ValidExternalPath(entry.Path) {
			return fmt.Errorf("invalid absolute path on node %q", entry.Path)
		}
		body = entry
	} else {
		method, result = http.MethodDelete, "Unlinked"
		body = map[string]string{"project": project, "name": entry.Name}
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
		fmt.Fprintf(tw, "%s\t%s\t%s\n", resourceScope(e.Project), e.Name, e.Path)
	}
	return tw.Flush()
}
