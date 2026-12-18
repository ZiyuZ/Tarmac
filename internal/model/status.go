package model

// StatusSnapshot is the polling API. Keep it independent of full job and node records.
type StatusSnapshot struct {
	Nodes   []StatusNode  `json:"nodes,omitzero"`
	Batches []StatusBatch `json:"batches,omitzero"`
	Jobs    []StatusJob   `json:"jobs"`
}

type StatusNode struct {
	ID      string     `json:"id"`
	Status  NodeStatus `json:"status"`
	Enabled bool       `json:"enabled"`
	Paused  bool       `json:"paused,omitempty"`
	GPUs    int        `json:"gpus"`
}

type StatusBatch struct {
	TTLSec    int64             `json:"ttl_sec,omitempty"`
	ExpiresAt int64             `json:"expires_at,omitempty"`
	ID        string            `json:"id"`
	Priority  int               `json:"priority,omitempty"`
	Paused    bool              `json:"paused,omitempty"`
	Archived  bool              `json:"archived,omitempty"`
	Counts    map[JobStatus]int `json:"counts"`
}

type StatusJob struct {
	ID           string    `json:"id"`
	BatchID      string    `json:"batch_id"`
	Name         string    `json:"name"`
	Status       JobStatus `json:"status"`
	AssignedNode string    `json:"assigned_node,omitempty"`
	ExecutionID  string    `json:"execution_id,omitempty"`
	Attempt      int       `json:"attempt,omitempty"`
	StageProgress
	StageIndex      int      `json:"stage_index,omitempty"`
	StageETASeconds int64    `json:"stage_eta_sec,omitempty"`
	Percent         *float64 `json:"percent,omitempty"`
}
