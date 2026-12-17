package controller

import (
	"context"
	"log"
	"sync"
	"time"
)

func (c *Controller) archiveCompletedBatches(ctx context.Context, ids []string, cutoff *int64) ([]string, error) {
	archived, err := c.store.ArchiveCompletedBatches(ctx, ids, cutoff)
	if err == nil && len(archived) > 0 {
		c.events.Publish("batches_archived", archived)
	}
	return archived, err
}

func (c *Controller) archiveEphemeral(ctx context.Context, ids []string) {
	archived, err := c.store.ArchiveEphemeral(ctx, ids)
	if err != nil && ctx.Err() == nil {
		log.Printf("archive temporary batches: %v", err)
	}
	for _, id := range archived {
		// Send the deadline along with the status so an open UI can display it.
		if b, err := c.store.GetBatch(ctx, id); err == nil {
			c.events.Publish("batch_updated", b)
		}
	}
}

// Apply persisted policies before serving the first request. Later checks
// run independently of the scheduler so slow workspace syncs cannot delay them.
func (c *Controller) startRetentionLoop(ctx context.Context) func() {
	ctx, cancel := context.WithCancel(ctx)
	check := func() {
		c.archiveEphemeral(ctx, nil)
		// Serialize the check with settings changes, including disabling it.
		c.settingsWriteMu.Lock()
		defer c.settingsWriteMu.Unlock()
		settings := c.getSettings()
		c.autoArchive(ctx, settings.AutoArchiveHours)
		c.pruneNodeUsage(ctx, settings.UsageRetentionHours)
	}
	check()
	var wg sync.WaitGroup
	wg.Go(func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				check()
			}
		}
	})
	return func() {
		cancel()
		wg.Wait()
	}
}

func (c *Controller) pruneNodeUsage(ctx context.Context, hours int) {
	if hours < 1 {
		return
	}
	cutoff := time.Now().Add(-time.Duration(hours) * time.Hour).Unix()
	if err := c.store.DeleteNodeUsageBefore(ctx, cutoff); err != nil && ctx.Err() == nil {
		log.Printf("node usage cleanup failed, will retry on the next check: %v", err)
	}
}

func (c *Controller) autoArchive(ctx context.Context, hours int) {
	if hours == 0 {
		return
	}
	cutoff := time.Now().Add(-time.Duration(hours) * time.Hour).Unix()
	if _, err := c.archiveCompletedBatches(ctx, nil, &cutoff); err != nil && ctx.Err() == nil {
		log.Printf("auto-archive failed, will retry on the next check: %v", err)
	}
}
