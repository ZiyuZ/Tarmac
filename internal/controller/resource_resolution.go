package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/transport"
)

type resourceAccess int

const (
	requireReadyWorker resourceAccess = iota
	allowDrainingWorker
)

func (c *Controller) resourceWorker(ctx context.Context, id string, access resourceAccess) (transport.WorkerClient, string, error) {
	client, ok := c.transport.Client(id)
	if !ok {
		return nil, "", errWorkerOffline
	}
	// The handshake only leaves protocol-compatible workers draining.
	// Keep their live namespace readable until the connection is replaced.
	if access != allowDrainingWorker && c.transport.Draining(id) {
		return nil, "", errWorkerUpgrading
	}
	c.mu.RLock()
	status := c.nodeStatuses[id]
	c.mu.RUnlock()
	if status == nil {
		var err error
		status, err = client.Status(ctx)
		if err != nil {
			return nil, "", err
		}
	}
	return client, status.StorageID, nil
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
	client, storage, err := c.resourceWorker(ctx, id, allowDrainingWorker)
	if err != nil {
		writeResourceFailure(w, err)
		return
	}
	refs, err := c.store.VisibleReferences(ctx, id, project)
	if err != nil {
		writeErr(w, err)
		return
	}
	result, err := client.ResolveResources(ctx, model.ResolveResourcesRequest{StorageID: storage,
		ResourceRoot: node.ResourceRoot, Project: project, References: refs, Sizes: q.Get("sizes") == "1"})
	if err != nil {
		writeResourceFailure(w, err)
		return
	}
	writeJSON(w, 200, result)
}

// Offline registration is supported. Resolution rechecks for conflicts because
// a disconnected worker or a running job may have created another entry.
func (c *Controller) registerReference(ctx context.Context, node *model.Node, ref model.ExternalResource) error {
	if ref.Token == "" {
		client, storage, err := c.resourceWorker(ctx, node.ID, allowDrainingWorker)
		if err == nil {
			result, err := client.ResolveResources(ctx, model.ResolveResourcesRequest{
				StorageID: storage, ResourceRoot: node.ResourceRoot, Project: ref.Project})
			if err != nil {
				return err
			}
			for _, entry := range result.Entries {
				if entry.Project == ref.Project && entry.Name == ref.Name {
					return fmt.Errorf("%w: managed resource %q in this scope", model.ErrAlreadyExists, ref.Name)
				}
			}
		}
	}
	return c.store.SaveExternalResource(ctx, node.ID, ref)
}

// Only the recorded node path can be removed. The registry generation and
// worker file identity must both match the preview before deletion proceeds.
func (c *Controller) deleteReferenceSource(ctx context.Context, node *model.Node, ref model.ExternalResource, sourceToken string) (model.DeleteSourceResponse, error) {
	var empty model.DeleteSourceResponse
	if node.Kind != model.NodeKindSSH && node.Kind != model.NodeKindLocal {
		return empty, fmt.Errorf("%w: source deletion requires a managed node", model.ErrInvalidInput)
	}
	refs, err := c.store.ListExternalResources(ctx, node.ID, nil)
	if err != nil {
		return empty, err
	}
	req := model.DeleteSourceRequest{ResourceRoot: node.ResourceRoot, SourceToken: sourceToken}
	for _, other := range refs {
		if other == ref {
			req.Reference = other
		} else {
			req.Protected = append(req.Protected, other.Path)
		}
	}
	if req.Reference.Token == "" {
		return empty, fmt.Errorf("%w: registration changed, refresh the listing", model.ErrConflict)
	}
	if node.Kind == model.NodeKindLocal {
		dir, err := filepath.Abs(c.cfg.DataDir)
		if err != nil {
			return empty, err
		}
		req.Protected = append(req.Protected, dir)
	}
	client, storage, err := c.resourceWorker(ctx, node.ID, requireReadyWorker)
	if err != nil {
		return empty, err
	}
	req.StorageID = storage
	result, err := client.DeleteSource(ctx, req)
	if err != nil {
		return empty, err
	}
	if sourceToken == "" {
		if result.SourceToken == "" || result.Removed {
			return empty, errors.New("invalid worker deletion preview")
		}
		return result, nil
	}
	if !result.Removed {
		return empty, errors.New("worker did not confirm source deletion")
	}
	c.storage.invalidate(node.ID)
	// Complete registry cleanup even if the browser has gone away.
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := c.store.UnlinkExternalResource(cleanup, node.ID, ref); err != nil {
		return empty, fmt.Errorf("source removed, unlink the remaining registration: %w", err)
	}
	return result, nil
}
