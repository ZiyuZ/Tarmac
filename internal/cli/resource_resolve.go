package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"text/tabwriter"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// Root listings and exact lookups use the same server-side resolution as jobs.
func (c *apiClient) resolveResource(endpoint, project, name string, sizes bool, out resourceOutput) error {
	query := url.Values{}
	if project != "" {
		query.Set("project", project)
	}
	if sizes {
		query.Set("sizes", "1")
		c.http.Timeout = 0
	}
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	var list model.ResourceResolution
	_, raw, err := c.doJSON(context.Background(), http.MethodGet, endpoint, nil, &list)
	if err != nil {
		return err
	}
	if name == "" {
		return writeResourceList(out, list.Entries, raw,
			func(e model.ResolvedResource) (string, string) { return e.Name, e.Path },
			func(entries []model.ResolvedResource) error { return printResolvedResources(out.w, entries, sizes) })
	}
	for _, entry := range list.Entries {
		if entry.Name != name {
			continue
		}
		if out.text {
			_, err = fmt.Fprintln(out.w, entry.Path)
			return err
		}
		return json.NewEncoder(out.w).Encode(map[string]string{
			"name": entry.Name, "path": entry.Path, "project": entry.Project, "kind": entry.Kind,
		})
	}
	return fmt.Errorf("resource %q not found", name)
}

func resourceScope(project string) string {
	if project == "" {
		return "shared"
	}
	return "project/" + project
}

func printResolvedResources(w io.Writer, entries []model.ResolvedResource, sizes bool) error {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tSCOPE\tKIND\tSIZE\tNODE PATH")
	for _, entry := range entries {
		name, size := entry.Name, "-"
		if entry.Kind == "managed" {
			name, size = managedResourceLabel(entry.ResourceEntry, sizes)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", name, resourceScope(entry.Project), entry.Kind, size, entry.Path)
	}
	return tw.Flush()
}
