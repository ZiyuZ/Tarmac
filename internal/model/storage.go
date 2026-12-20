package model

// StorageSnapshot is a point-in-time sum of regular file lengths. An empty
// node identifies the controller. A failed measurement keeps its known bytes.
type StorageSnapshot struct {
	Node            string            `json:"node"`
	ScannedAt       int64             `json:"scanned_at"`
	Stale           bool              `json:"stale,omitempty"`
	Jobs            []StorageJob      `json:"jobs"`
	Resources       []StorageResource `json:"resources"`
	ExternalScanned bool              `json:"external_scanned"`
	Errors          map[string]string `json:"errors,omitempty"`
}

type StorageJob struct {
	JobID          string    `json:"job_id"`
	BatchID        string    `json:"batch_id"`
	Name           string    `json:"name"`
	Project        string    `json:"project"`
	Status         JobStatus `json:"status"`
	Archived       bool      `json:"archived"`
	LogsBytes      int64     `json:"logs_bytes,omitempty"`
	ArtifactsBytes int64     `json:"artifacts_bytes,omitempty"`
	StorageSize
}

type StorageSize struct {
	Bytes int64  `json:"bytes"`
	Error string `json:"error,omitempty"`
}

type StorageResource struct {
	Scope   string `json:"scope"`
	Project string `json:"project"`
	Name    string `json:"name"`
	IsDir   bool   `json:"is_dir,omitempty"`
	StorageSize
}

// WorkerStorageRequest is read-only, including for running jobs. The controller
// supplies output identities and only explicitly requested external references.
type WorkerStorageRequest struct {
	StorageID    string             `json:"storage_id"`
	ResourceRoot string             `json:"resource_root"`
	Outputs      []StorageTarget    `json:"outputs"`
	External     []ExternalResource `json:"external,omitempty"`
}

type StorageTarget struct {
	JobID        string   `json:"job_id"`
	BatchID      string   `json:"batch_id"`
	JobName      string   `json:"job_name"`
	StorageID    string   `json:"storage_id"`
	OutputDir    string   `json:"output_dir"`
	ExecutionIDs []string `json:"execution_ids"`
}

type WorkerStorageResponse struct {
	Outputs   map[string]StorageSize `json:"outputs"`
	Resources []StorageResource      `json:"resources"`
	Errors    map[string]string      `json:"errors,omitempty"`
}
