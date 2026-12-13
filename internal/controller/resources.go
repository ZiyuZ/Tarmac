package controller

import (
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
