package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/syncer"
	"github.com/ZiyuZ/Tarmac/internal/transport"
)

type resourceAccess int

const (
	requireReadyWorker resourceAccess = iota
	allowDrainingWorker
)

func (c *Controller) resourceWorker(id string, access resourceAccess) (transport.WorkerClient, error) {
	client, ok := c.transport.Client(id)
	if !ok {
		return nil, errWorkerOffline
	}
	if access != allowDrainingWorker && c.transport.Draining(id) {
		return nil, errWorkerUpgrading
	}
	return client, nil
}

func writeResourceFailure(w http.ResponseWriter, err error) {
	var rpc *transport.HTTPStatusError
	if !errors.As(err, &rpc) {
		writeErr(w, err)
		return
	}
	var body struct {
		Error string `json:"error"`
	}
	if rpc.StatusCode >= 400 && rpc.StatusCode < 500 && json.Unmarshal([]byte(rpc.Body), &body) == nil && body.Error != "" {
		writeJSONError(w, rpc.StatusCode, body.Error)
	} else {
		writeJSONError(w, 502, err.Error())
	}
}

func resourceRoot(kind model.NodeKind, current string, value *string) (string, error) {
	root := current
	if value != nil {
		root = strings.TrimSpace(*value)
	}
	if root == "" {
		return "", nil
	}
	if strings.HasPrefix(root, "/") || strings.HasPrefix(root, "~/") {
		if kind == model.NodeKindDirect {
			return "", fmt.Errorf("%w: direct nodes require a relative resource directory", model.ErrInvalidInput)
		}
		if strings.ContainsAny(root, "\x00\r\n") || strings.Contains("/"+root+"/", "/../") || path.Clean(root) == "/" || path.Clean(root) == "~" {
			return "", fmt.Errorf("%w: invalid resource directory", model.ErrInvalidInput)
		}
	} else if !model.ValidResourceSubtree(strings.TrimRight(root, "/")) {
		return "", fmt.Errorf("%w: invalid resource directory or overlap with worker storage", model.ErrInvalidInput)
	}
	return path.Clean(root), nil
}

func (c *Controller) handleResources(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	node, err := c.store.GetNode(r.Context(), id)
	if err != nil {
		writeErr(w, err)
		return
	}
	q := r.URL.Query()
	access := requireReadyWorker
	if r.Method == http.MethodGet && q.Get("download") != "1" {
		access = allowDrainingWorker
	}
	client, err := c.resourceWorker(id, access)
	if err != nil {
		writeResourceFailure(w, err)
		return
	}
	if r.Method == http.MethodPut && q.Get("path") != "" {
		lock := c.resourceLock(id)
		lock.RLock()
		conflictErr := c.checkExternalResourceConflict(r.Context(), id, q.Get("project"), q.Get("path"))
		lock.RUnlock()
		if conflictErr != nil {
			writeErr(w, conflictErr)
			return
		}
	}
	q.Set("root", node.ResourceRoot)
	resp, err := client.Resources(r.Context(), r.Method, q, r.Body, r.ContentLength)
	if err != nil {
		writeJSONError(w, http.StatusBadGateway, err.Error())
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		writeJSONError(w, http.StatusBadGateway, "unexpected worker redirect")
		return
	}
	if resp.StatusCode == http.StatusOK && (r.Method == http.MethodPut || r.Method == http.MethodDelete) {
		c.markStorageStale(id)
	}
	// When listing projects, merge reference-only projects so callers need one request.
	if resp.StatusCode == http.StatusOK && r.Method == http.MethodGet && q.Get("scope") == "projects" {
		var list model.ResourceList
		if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
			writeJSONError(w, http.StatusBadGateway, err.Error())
			return
		}
		if refs, err := c.store.ListExternalResources(r.Context(), id, nil); err == nil {
			seen := make(map[string]bool, len(list.Entries))
			for _, e := range list.Entries {
				seen[e.Name] = true
			}
			for _, ref := range refs {
				if ref.Project != "" && !seen[ref.Project] {
					seen[ref.Project] = true
					list.Entries = append(list.Entries, model.ResourceEntry{Name: ref.Project, IsDir: true})
				}
			}
			sort.Slice(list.Entries, func(i, j int) bool { return list.Entries[i].Name < list.Entries[j].Name })
		}
		writeJSON(w, http.StatusOK, list)
		return
	}
	if resp.StatusCode == http.StatusOK && q.Get("download") == "1" {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(q.Get("path"))}))
	} else {
		w.Header().Set("Content-Type", "application/json")
	}
	if length := resp.Header.Get("Content-Length"); length != "" {
		w.Header().Set("Content-Length", length)
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(resp.StatusCode)
	if _, err := io.Copy(w, resp.Body); err != nil {
		panic(http.ErrAbortHandler)
	}
}

func (c *Controller) handleExternalResources(w http.ResponseWriter, r *http.Request) {
	ctx, node := r.Context(), r.PathValue("id")
	target, err := c.store.GetNode(ctx, node)
	if err != nil {
		writeErr(w, err)
		return
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		var project *string
		q := r.URL.Query()
		if q.Has("project") {
			value := q.Get("project")
			if len(q["project"]) != 1 || value != "" && !model.ValidProjectName(value) {
				writeJSONError(w, http.StatusBadRequest, "invalid project")
				return
			}
			project = &value
		}
		entries, err := c.store.ListExternalResources(ctx, node, project)
		if err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
		return
	}
	var body struct {
		Project *string `json:"project"`
		Name    string  `json:"name"`
		Path    string  `json:"path"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&body) != nil || dec.Decode(new(any)) != io.EOF || body.Project == nil || !model.ValidExternalName(body.Name) ||
		(*body.Project != "" && !model.ValidProjectName(*body.Project)) {
		writeJSONError(w, http.StatusBadRequest, "expected project (empty for shared) and a resource name")
		return
	}
	ref := model.ExternalResource{Project: *body.Project, Name: body.Name, Path: body.Path}
	lock := c.resourceLock(node)
	lock.Lock()
	defer lock.Unlock()
	switch r.Method {
	case http.MethodPut:
		err = c.registerReference(ctx, target, ref)
	case http.MethodDelete:
		err = c.store.UnlinkExternalResource(ctx, node, ref)
	}
	if err != nil {
		writeResourceFailure(w, err)
		return
	}
	c.markStorageStale(node)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (c *Controller) handleResolveResources(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	project := q.Get("project")
	if len(q["project"]) > 1 || project != "" && !model.ValidProjectName(project) {
		writeJSONError(w, 400, "invalid project")
		return
	}
	id := r.PathValue("id")
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
	defer cancel()
	node, err := c.store.GetNode(ctx, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	client, err := c.resourceWorker(id, allowDrainingWorker)
	if err != nil {
		writeResourceFailure(w, err)
		return
	}
	refs, err := c.store.VisibleReferences(ctx, id, project)
	if err != nil {
		writeErr(w, err)
		return
	}
	result, err := client.ResolveResources(ctx, model.ResolveResourcesRequest{
		ResourceRoot: node.ResourceRoot, Project: project, References: refs, Sizes: q.Get("sizes") == "1",
	})
	if err != nil {
		writeResourceFailure(w, err)
		return
	}
	writeJSON(w, 200, result)
}

func (c *Controller) registerReference(ctx context.Context, node *model.Node, ref model.ExternalResource) error {
	if client, err := c.resourceWorker(node.ID, allowDrainingWorker); err == nil {
		result, err := client.ResolveResources(ctx, model.ResolveResourcesRequest{
			ResourceRoot: node.ResourceRoot, Project: ref.Project,
		})
		if err != nil {
			return err
		}
		for _, entry := range result.Entries {
			if entry.Project == ref.Project && entry.Name == ref.Name {
				return fmt.Errorf("%w: managed resource %q in this scope", model.ErrAlreadyExists, ref.Name)
			}
		}
	}
	return c.store.SaveExternalResource(ctx, node.ID, ref)
}

func (c *Controller) handlePromoteResource(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		SourcePath string `json:"source_path"`
		DestPath   string `json:"dest_path"`
		Scope      string `json:"scope"`
		Project    string `json:"project"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&body) != nil || dec.Decode(new(any)) != io.EOF {
		writeJSONError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	sourcePath := strings.TrimSpace(strings.TrimPrefix(body.SourcePath, "./"))
	if !model.ValidResourcePath(sourcePath) {
		writeJSONError(w, http.StatusBadRequest, "invalid source_path")
		return
	}
	destPath := strings.TrimSpace(body.DestPath)
	if destPath == "" {
		destPath = path.Base(sourcePath)
	}
	if !model.ValidResourcePath(destPath) {
		writeJSONError(w, http.StatusBadRequest, "invalid dest_path")
		return
	}
	scope := strings.TrimSpace(body.Scope)
	if scope == "" {
		scope = "project"
	}
	project := strings.TrimSpace(body.Project)
	if scope == "shared" && project != "" {
		writeJSONError(w, http.StatusBadRequest, "project cannot be set for shared scope")
		return
	}
	if scope != "project" && scope != "shared" {
		writeJSONError(w, http.StatusBadRequest, "scope must be project or shared")
		return
	}

	ctx := r.Context()
	job, err := c.store.GetJob(ctx, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	if job.AssignedNode == "" || job.OutputDir == "" {
		writeJSONError(w, http.StatusBadRequest, "job has no output directory on a node")
		return
	}
	if scope == "project" {
		if project == "" {
			project = syncer.ResolveProjectName(job.WorkDir)
		}
		if !model.ValidProjectName(project) {
			writeJSONError(w, http.StatusBadRequest, "invalid project name")
			return
		}
	}
	node, err := c.store.GetNode(ctx, job.AssignedNode)
	if err != nil {
		writeErr(w, err)
		return
	}
	client, err := c.resourceWorker(node.ID, requireReadyWorker)
	if err != nil {
		writeResourceFailure(w, err)
		return
	}

	refProject := project
	if scope == "shared" {
		refProject = ""
	}
	lock := c.resourceLock(node.ID)
	lock.RLock()
	conflictErr := c.checkExternalResourceConflict(ctx, node.ID, refProject, destPath)
	lock.RUnlock()
	if conflictErr != nil {
		writeErr(w, conflictErr)
		return
	}

	promoteCtx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	result, err := client.PromoteResource(promoteCtx, model.PromoteResourceRequest{
		ResourceRoot: node.ResourceRoot,
		Scope:        scope,
		Project:      project,
		OutputDir:    job.OutputDir,
		SourcePath:   sourcePath,
		DestPath:     destPath,
	})
	if err != nil {
		writeResourceFailure(w, err)
		return
	}
	c.markStorageStale(node.ID)
	result.Node = node.ID
	writeJSON(w, http.StatusOK, result)
}

func (c *Controller) checkExternalResourceConflict(ctx context.Context, nodeID, project, relPath string) error {
	topName, _, _ := strings.Cut(relPath, "/")
	refs, err := c.store.ListExternalResources(ctx, nodeID, &project)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		if ref.Name == topName {
			return fmt.Errorf("%w: this name is already registered in the same scope", model.ErrConflict)
		}
	}
	return nil
}
