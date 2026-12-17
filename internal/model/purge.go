package model

import (
	"path/filepath"
	"strings"
)

type PurgeRequest struct {
	Force         bool              `json:"force,omitempty"`
	CancelledOnly bool              `json:"cancelled_only,omitempty"`
	IDs           []string          `json:"ids"`
	DryRun        bool              `json:"dry_run"`
	Tokens        map[string]string `json:"tokens,omitempty"`
}

type PurgeHistoryGap struct {
	JobID    string `json:"job_id"`
	Name     string `json:"name"`
	Attempts int    `json:"attempts"`
	Recorded int    `json:"recorded"`
}

type PurgeResult struct {
	ForceToken  string            `json:"force_token,omitempty"`
	HistoryGaps []PurgeHistoryGap `json:"history_gaps,omitempty"`
	ID          string            `json:"id"`
	Status      string            `json:"status"`
	Bytes       int64             `json:"bytes"`
	Token       string            `json:"token,omitempty"`
	Error       string            `json:"error,omitempty"`
}

type PurgeResponse struct {
	Batches []PurgeResult `json:"batches"`
}

// One output directory may be shared by successive attempts of the same job.
type WorkerPurgeRequest struct {
	StorageID    string   `json:"storage_id"`
	BatchID      string   `json:"batch_id"`
	JobName      string   `json:"job_name"`
	OutputDir    string   `json:"output_dir"`
	ExecutionIDs []string `json:"execution_ids"`
	DryRun       bool     `json:"dry_run"`
}

type WorkerPurgeResponse struct {
	StorageID string `json:"storage_id"`
	Bytes     int64  `json:"bytes"`
	Removed   bool   `json:"removed"`
}

// Batch IDs and job names are single components on both controller and worker.
func ValidPathComponent(name string) bool {
	return filepath.IsLocal(name) && name != "." && !strings.ContainsAny(name, "/\\:\x00") && name == strings.TrimSpace(name) && !strings.HasSuffix(name, ".")
}
