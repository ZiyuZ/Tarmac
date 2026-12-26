package model

import (
	"path/filepath"
	"strings"
)

type PurgeRequest struct {
	IDs    []string `json:"ids"`
	DryRun bool     `json:"dry_run"`
}

type PurgeResult struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Bytes  int64  `json:"bytes"`
	Error  string `json:"error,omitempty"`
}

type PurgeResponse struct {
	Batches []PurgeResult `json:"batches"`
}

type WorkerPurgeRequest struct {
	BatchID   string `json:"batch_id"`
	JobName   string `json:"job_name"`
	OutputDir string `json:"output_dir"`
	DryRun    bool   `json:"dry_run"`
}

type WorkerPurgeResponse struct {
	Bytes   int64 `json:"bytes"`
	Removed bool  `json:"removed"`
}

// Batch IDs and job names are single components on both controller and worker.
func ValidPathComponent(name string) bool {
	return filepath.IsLocal(name) && name != "." && !strings.ContainsAny(name, "/\\:\x00") && name == strings.TrimSpace(name) && !strings.HasSuffix(name, ".")
}
