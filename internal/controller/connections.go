package controller

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

var (
	errWorkerOffline   = errors.New("worker offline")
	errWorkerUpgrading = errors.New("worker awaiting upgrade")
)

// Serialize connection changes per node. A slow SSH handshake must not hold
// up scheduling, other nodes, or a request to stop reconnecting.
type nodeConnection struct {
	sync.Mutex
	revision  uint64 // Configuration only. Writers hold both the connection and queue locks.
	telemetry nodeTelemetry
	next      time.Time
	delay     time.Duration
	cancelMu  sync.Mutex
	cancel    context.CancelFunc
}

func (c *Controller) connection(id string) *nodeConnection {
	v, _ := c.connections.LoadOrStore(id, &nodeConnection{})
	return v.(*nodeConnection)
}

func (nc *nodeConnection) interrupt() {
	nc.cancelMu.Lock()
	defer nc.cancelMu.Unlock()
	if nc.cancel != nil {
		nc.cancel()
	}
}

func (nc *nodeConnection) retryLater() {
	nc.delay = min(time.Minute, max(2*time.Second, 2*nc.delay))
	nc.next = time.Now().Add(nc.delay)
}

func (nc *nodeConnection) reset() {
	nc.next = time.Time{}
	nc.delay = 0
}

// Called with the node lock held. Re-read the intent after acquiring the
// lock, since a scheduler snapshot can predate a manual stop or deletion.
func (c *Controller) restoreNode(ctx context.Context, id string, nc *nodeConnection) {
	if time.Now().Before(nc.next) {
		nc.Unlock()
		return
	}
	c.connecting.Go(func() {
		defer nc.Unlock()
		node, err := c.store.GetNode(ctx, id)
		if err != nil || !node.Enabled || !node.AutoConnect {
			return
		}
		if _, exists := c.transport.Client(id); exists {
			return
		}
		if err := c.connectNode(ctx, node, nc); err != nil && ctx.Err() == nil {
			log.Printf("reconnect node %s: %v (retry in %s)", id, err, nc.delay)
		}
	})
}

func (c *Controller) connectNode(ctx context.Context, node *model.Node, nc *nodeConnection) error {
	if !node.Enabled {
		return fmt.Errorf("%w: node is disabled", model.ErrInvalidInput)
	}
	attempt, cancel := context.WithTimeout(ctx, 90*time.Second)
	nc.cancelMu.Lock()
	nc.cancel = cancel
	nc.cancelMu.Unlock()
	defer func() {
		cancel()
		nc.cancelMu.Lock()
		nc.cancel = nil
		nc.cancelMu.Unlock()
	}()
	node.AutoConnect = true
	node.Status = model.NodeStatusStarting
	node.LastError = ""
	if err := c.store.UpdateNode(ctx, node); err != nil {
		return err
	}
	c.publishNode(node)
	_, err := c.transport.StartNode(attempt, node)
	if err != nil {
		nc.retryLater()
		node.Status = model.NodeStatusError
		node.LastError = err.Error()
	} else {
		node.Status = model.NodeStatusOnline
		node.LastSeenAt = model.NowUnix()
	}
	// Persist the actual worker port, including for a detached local worker.
	if saveErr := c.store.UpdateNode(context.WithoutCancel(ctx), node); saveErr != nil {
		return errors.Join(err, saveErr)
	}
	c.publishNode(node)
	return err
}

// Caller holds nc to serialize telemetry and connection changes.
func (c *Controller) clearNodeStatus(id string, nc *nodeConnection) {
	nc.telemetry = nodeTelemetry{}
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.nodeStatuses, id)
}
