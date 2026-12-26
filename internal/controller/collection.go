package controller

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/logpage"
	"github.com/ZiyuZ/Tarmac/internal/model"
	"github.com/ZiyuZ/Tarmac/internal/safefs"
	"github.com/ZiyuZ/Tarmac/internal/transport"
)

func (c *Controller) collectArtifacts(ctx context.Context, client transport.WorkerClient, job *model.Job, execID string) []model.ArtifactInfo {
	var collected []model.ArtifactInfo
	var totalBytes int64
	destBase := filepath.Join(c.cfg.DataDir, "artifacts", job.BatchID, job.ID)
	limitBytes := c.cfg.ArtifactLimitBytes
	if s := c.getSettings(); s.ArtifactMaxMB > 0 {
		limitBytes = int64(s.ArtifactMaxMB) * 1024 * 1024
	}

	list := func(dir string) (*model.WorkerFilesListResponse, error) {
		return client.FilesList(ctx, execID, dir)
	}
	collect := func(rel string, entry model.WorkerFileEntry) error {
		if entry.SizeBytes < 0 || entry.SizeBytes > limitBytes-totalBytes {
			return nil
		}
		f, err := safefs.CreateConfined(destBase, rel)
		if err != nil {
			return nil
		}
		defer f.Close()
		n, err := client.DownloadFile(ctx, execID, entry.Path, f)
		if err == nil {
			totalBytes += n
			collected = append(collected, model.ArtifactInfo{Path: rel, SizeBytes: n})
		}
		return ctx.Err()
	}

	// Artifact collection is best effort. Share the byte budget across directories.
	if files, err := list("artifacts"); err == nil {
		_ = safefs.WalkArtifacts(files.Entries, list, collect)
	}
	if job.CollectGlob != "" {
		globs := strings.Split(job.CollectGlob, ",")
		if files, err := list(""); err == nil {
			_ = safefs.WalkArtifacts(files.Entries, nil, func(rel string, entry model.WorkerFileEntry) error {
				if matchesAnyGlob(entry.Name, globs) {
					return collect(rel, entry)
				}
				return nil
			})
		}
	}

	return collected
}

func (c *Controller) logPath(jobID string) string {
	return filepath.Join(c.cfg.DataDir, "logs", jobID+".log")
}

// Both automatic and manual retries pass through claimJob. Move the old
// archive before assigning the next execution ID, even if sync later fails.
// A fresh directory lets Rename preserve old archives without overwriting.
func (c *Controller) archiveAttemptLog(job *model.Job) error {
	if job.Attempt == 0 {
		return nil
	}
	path := c.logPath(job.ID)
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	dir, err := os.MkdirTemp(filepath.Dir(path), fmt.Sprintf("%s.attempt-%d-", job.ID, job.Attempt))
	if err != nil {
		return err
	}
	if err := os.Rename(path, filepath.Join(dir, filepath.Base(path))); err != nil {
		_ = os.Remove(dir)
		return err
	}
	return nil
}

func (c *Controller) collectFinalLog(ctx context.Context, client transport.WorkerClient, job *model.Job, execID string) error {
	path := c.logPath(job.ID)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// Readers prefer this archive over worker output. Only expose a complete file.
	f, err := os.CreateTemp(dir, ".collect-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	var offset int64
	for {
		page, err := client.Logs(ctx, execID, logpage.Query{Offset: offset}, 65536)
		if err != nil {
			f.Close()
			return err
		}
		if page == nil || (!page.EOF && page.NextOffset <= offset) {
			f.Close()
			return fmt.Errorf("incomplete log at offset %d", offset)
		}
		if _, err := f.WriteString(page.Data); err != nil {
			f.Close()
			return err
		}
		if page.EOF {
			break
		}
		offset = page.NextOffset
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func matchesAnyGlob(name string, globs []string) bool {
	for _, g := range globs {
		g = strings.TrimSpace(g)
		if g == "" {
			continue
		}
		if ok, _ := filepath.Match(g, name); ok {
			return true
		}
	}
	return false
}
