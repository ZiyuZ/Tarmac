package controller

import (
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func resourceRoot(kind model.NodeKind, current string, value *string) (string, error) {
	root := current
	if value != nil {
		root = strings.TrimSpace(*value)
	}
	if root == "" {
		return "", nil
	}
	// These paths refer to the worker, not the controller's filesystem.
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
	client, ok := c.transport.Client(id)
	if !ok {
		writeJSONError(w, http.StatusServiceUnavailable, "worker is not connected")
		return
	}
	// Do not start a file transfer on a worker waiting for replacement.
	if c.transport.Draining(id) {
		writeJSONError(w, http.StatusServiceUnavailable, "managed resources unavailable until the worker finishes its current jobs and updates")
		return
	}
	c.mu.RLock()
	status := c.nodeStatuses[id]
	c.mu.RUnlock()
	// A newly connected node can accept uploads before its first scheduler poll.
	if status == nil {
		status, err = client.Status(r.Context())
		if err != nil {
			writeJSONError(w, http.StatusBadGateway, err.Error())
			return
		}
	}
	q := r.URL.Query()
	q.Set("root", node.ResourceRoot)
	q.Set("storage_id", status.StorageID)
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

// External resources are node configuration. This handler never forwards an
// arbitrary path to worker filesystem operations, even when a node is online.
func (c *Controller) handleExternalResources(w http.ResponseWriter, r *http.Request) {
	ctx, node := r.Context(), r.PathValue("id")
	if _, err := c.store.GetNode(ctx, node); err != nil {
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
		Token   string  `json:"token"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&body) != nil || dec.Decode(new(any)) != io.EOF || body.Project == nil || !model.ValidExternalName(body.Name) ||
		(*body.Project != "" && !model.ValidProjectName(*body.Project)) {
		writeJSONError(w, http.StatusBadRequest, "expected project (empty for shared) and a resource name")
		return
	}
	ref := model.ExternalResource{Project: *body.Project, Name: body.Name, Path: body.Path, Token: body.Token}
	var err error
	switch r.Method {
	case http.MethodPut:
		err = c.store.SaveExternalResource(ctx, node, ref)
	case http.MethodDelete:
		if ref.Token == "" {
			writeJSONError(w, http.StatusBadRequest, "missing registration token")
			return
		}
		err = c.store.UnlinkExternalResource(ctx, node, ref)
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
