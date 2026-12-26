package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Common domain errors.
var (
	ErrNotFound      = errors.New("not found")
	ErrAlreadyExists = errors.New("already exists")
	ErrConflict      = errors.New("conflict")
	ErrCycleDetected = errors.New("dependency cycle detected")
	ErrInvalidInput  = errors.New("invalid input")
	ErrUnauthorized  = errors.New("unauthorized")
)

// NodeKind represents how the controller connects to a worker node.
type NodeKind string

const (
	NodeKindLocal  NodeKind = "local"
	NodeKindSSH    NodeKind = "ssh"
	NodeKindDirect NodeKind = "direct"
)

// AuthMode represents SSH authentication mode.
type AuthMode string

const (
	AuthModeKey      AuthMode = "key"
	AuthModePassword AuthMode = "password"
)

// NodeStatus represents the runtime status of a node.
type NodeStatus string

const (
	NodeStatusOnline   NodeStatus = "online"
	NodeStatusOffline  NodeStatus = "offline"
	NodeStatusStarting NodeStatus = "starting"
	NodeStatusError    NodeStatus = "error"
)

// JobStatus represents the lifecycle state of a job.
type JobStatus string

const (
	JobStatusQueued     JobStatus = "queued"
	JobStatusSyncing    JobStatus = "syncing"
	JobStatusRunning    JobStatus = "running"
	JobStatusCollecting JobStatus = "collecting"
	JobStatusSucceeded  JobStatus = "succeeded"
	JobStatusFailed     JobStatus = "failed"
	JobStatusCancelled  JobStatus = "cancelled"
	JobStatusBlocked    JobStatus = "blocked"
)

// IsTerminal reports whether the job status is a final state.
func (s JobStatus) IsTerminal() bool {
	switch s {
	case JobStatusSucceeded, JobStatusFailed, JobStatusCancelled, JobStatusBlocked:
		return true
	default:
		return false
	}
}

// BatchFailurePolicy defines what happens to remaining jobs when a job fails.
type BatchFailurePolicy string

const (
	OnFailureContinue  BatchFailurePolicy = "continue"
	OnFailureStopBatch BatchFailurePolicy = "stop_batch"
)

// NotifyPolicy defines when notifications are emitted for a batch.
type NotifyPolicy string

const (
	NotifySmart       NotifyPolicy = "smart"
	NotifyBatchOnly   NotifyPolicy = "batch_only"
	NotifyEveryJob    NotifyPolicy = "every_job"
	NotifyFailureOnly NotifyPolicy = "failure_only"
	NotifyNone        NotifyPolicy = "none"
)

// NotifierKind represents the delivery mechanism of a notifier.
type NotifierKind string

const (
	NotifierKindCommand NotifierKind = "command"
	NotifierKindWebhook NotifierKind = "webhook"
)

// ParseNotifierRef splits a preset name from its optional, opaque target.
func ParseNotifierRef(ref string) (name, target string) {
	name, target, _ = strings.Cut(ref, ":")
	return strings.TrimSpace(name), strings.TrimSpace(target)
}

// GPUInfo describes a single GPU device reported by nvidia-smi and enriched by worker state.
type GPUInfo struct {
	Index               int    `json:"index"`
	UUID                string `json:"uuid"`
	Name                string `json:"name"`
	MemoryTotalMB       int    `json:"memory_total_mb"`
	MemoryFreeMB        int    `json:"memory_free_mb"`
	MemoryUsedMB        int    `json:"memory_used_mb"`
	Utilization         int    `json:"utilization"`
	ExternalBusy        bool   `json:"external_busy"`
	VRAMCapacityPending bool   `json:"vram_capacity_pending,omitempty"`
	AssignedJobID       string `json:"assigned_job_id,omitempty"`
}

// Node represents a compute node (local or remote SSH).
type Node struct {
	// Live telemetry only, keyed by execution ID to isolate retries.
	ExecutionActivity map[string]ExecutionActivity `json:"execution_activity,omitempty"`

	ID            string            `json:"id"`
	Kind          NodeKind          `json:"kind"`
	WorkerURL     string            `json:"worker_url,omitempty"`
	SSHHost       string            `json:"ssh_host,omitempty"`
	SSHUser       string            `json:"ssh_user,omitempty"`
	SSHPort       int               `json:"ssh_port"`
	AuthMode      AuthMode          `json:"auth_mode"`
	PasswordEnc   string            `json:"-"`
	WorkRoot      string            `json:"work_root"`
	ResourceRoot  string            `json:"resource_root"`
	DataDir       string            `json:"data_dir"`
	NvidiaSMI     string            `json:"nvidia_smi"`
	Priority      int               `json:"priority"`
	IsDefault     bool              `json:"is_default"`
	Enabled       bool              `json:"enabled"`
	Paused        bool              `json:"paused"`
	AutoConnect   bool              `json:"auto_connect"`
	Tags          []string          `json:"tags"`
	Env           map[string]string `json:"env"`
	Token         string            `json:"-"`
	WorkerPort    int               `json:"worker_port"`
	Status        NodeStatus        `json:"status"`
	LastError     string            `json:"last_error,omitempty"`
	LastSeenAt    int64             `json:"last_seen_at,omitempty"`
	GPUProbeError string            `json:"gpu_probe_error,omitempty"`
	GPUSampledAt  int64             `json:"gpu_sampled_at,omitempty"`
	GPUSnapshot   []GPUInfo         `json:"gpu_snapshot"`
	CPUPercent    float64           `json:"cpu_percent"`
	MemUsedMB     int               `json:"mem_used_mb"`
	MemTotalMB    int               `json:"mem_total_mb"`
	DiskFreeGB    float64           `json:"disk_free_gb"`
	DiskTotalGB   float64           `json:"disk_total_gb"`
	OSInfo        string            `json:"os_info,omitempty"`
	Hostname      string            `json:"hostname,omitempty"`
	CreatedAt     int64             `json:"created_at"`
	UpdatedAt     int64             `json:"updated_at"`
}

// NodeUsage records a time-series host & GPU resource snapshot for a node.
type NodeUsage struct {
	ID          int64   `json:"id"`
	NodeID      string  `json:"node_id"`
	CPUPercent  float64 `json:"cpu_percent"`
	MemUsedMB   int     `json:"mem_used_mb"`
	MemTotalMB  int     `json:"mem_total_mb"`
	GPUUtilAvg  float64 `json:"gpu_util_avg"`
	VRAMUsedMB  int     `json:"vram_used_mb"`
	VRAMTotalMB int     `json:"vram_total_mb"`
	CreatedAt   int64   `json:"created_at"`
}

// Zero keeps the original numeric precision.
func ValidReportDigits(n int) bool {
	return n == 0 || n >= 3 && n <= 12
}

// Settings stores configurable Controller runtime settings.
type Settings struct {
	ReportSignificantDigits  int    `json:"report_significant_digits"`
	UsageSampleIntervalSec   int    `json:"usage_sample_interval_sec"`
	UsageRetentionHours      int    `json:"usage_retention_hours"`
	AutoPurgeDays            int    `json:"auto_purge_days"`
	AutoArchiveHours         int    `json:"auto_archive_hours"`
	DefaultMaxRetries        int    `json:"default_max_retries"`
	DefaultOnFailure         string `json:"default_on_failure"`
	DefaultNotifyOn          string `json:"default_notify_on"`
	NotifyTTLMinutes         int    `json:"notify_ttl_minutes"`
	NotifyOnWebCancel        bool   `json:"notify_on_web_cancel"`
	DefaultNotifyDebounceSec int    `json:"default_notify_debounce_sec"`
	CancelGraceSeconds       int    `json:"cancel_grace_seconds"`
	ExternalGPUBusyPercent   int    `json:"external_gpu_busy_percent"`
	ArtifactMaxMB            int    `json:"artifact_max_mb"`
	RestrictWrites           bool   `json:"restrict_writes"`

	VRAMGuard VRAMGuard  `json:"vram_guard"`
	UI        UISettings `json:"ui"`
}

// Batch represents a group of related jobs.
type Batch struct {
	TTLSec            int64              `json:"ttl_sec,omitempty"`
	ExpiresAt         int64              `json:"expires_at,omitempty"`
	ID                string             `json:"id"`
	ProjectDir        string             `json:"project_dir,omitempty"`
	Priority          int                `json:"priority"`
	OnFailure         BatchFailurePolicy `json:"on_failure"`
	NotifyOn          NotifyPolicy       `json:"notify_on"`
	NotifierRef       string             `json:"notifier_ref,omitempty"`
	NotifyDebounceSec int                `json:"notify_debounce_sec"`
	SummaryCursorAt   int64              `json:"summary_cursor_at"`
	ArchivedAt        int64              `json:"archived_at,omitempty"`
	ArchiveToken      string             `json:"-"`
	PurgePending      bool               `json:"purge_pending,omitempty"`
	PurgeError        string             `json:"purge_error,omitempty"`
	Archived          bool               `json:"archived"`
	Paused            bool               `json:"paused"`
	CreatedAt         int64              `json:"created_at"`
	UpdatedAt         int64              `json:"updated_at"`
}

// ArtifactInfo describes a collected artifact file.
type ArtifactInfo struct {
	Path      string `json:"path"`
	SizeBytes int64  `json:"size_bytes"`
}

type SyncMode string

const (
	SyncTransferred SyncMode = "synced"
	SyncLocal       SyncMode = "local"
	SyncNoWorkDir   SyncMode = "no_work_dir"
)

// SyncSummary belongs to the last execution. An unfinished sync has no mode.
type SyncSummary struct {
	Mode      SyncMode `json:"mode,omitempty"`
	SourceDir string   `json:"source_dir,omitempty"`
	TargetDir string   `json:"target_dir,omitempty"`
	Uploaded  []string `json:"uploaded,omitempty"`
	Deleted   []string `json:"deleted,omitempty"`
}

// QueueReason describes a constraint observed in the latest scheduler pass.
// Reasons are transient and never stored as execution failures.
type QueueReason struct {
	Code   string `json:"code"`
	Node   string `json:"node,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// JobAttempt is an immutable outcome of one dispatch, including failures
// before the worker started the command. A missing exit code is not success.
type JobAttempt struct {
	ConfigRevision int         `json:"config_revision,omitempty"`
	StorageID      string      `json:"-"`
	OutputRemoved  bool        `json:"-"`
	OutputDir      string      `json:"-"`
	Attempt        int         `json:"attempt"`
	ExecutionID    string      `json:"execution_id,omitempty"`
	Status         JobStatus   `json:"status,omitempty"`
	AssignedNode   string      `json:"assigned_node,omitempty"`
	ExitCode       *int        `json:"exit_code,omitempty"`
	FailureKind    FailureKind `json:"failure_kind,omitempty"`
	FailureReason  string      `json:"failure_reason,omitempty"`
	StartedAt      int64       `json:"started_at,omitempty"`
	FinishedAt     int64       `json:"finished_at,omitempty"`
}

// Job represents a single execution task within a batch.
type Job struct {
	ConfigRevision   int               `json:"config_revision"`
	BatchPaused      bool              `json:"-"` // Read from the batch for pending dispatches.
	StorageID        string            `json:"-"`
	ID               string            `json:"id"`
	BatchID          string            `json:"batch_id"`
	Name             string            `json:"name"`
	Command          []string          `json:"command"`
	WorkDir          string            `json:"work_dir"`
	InjectPython     bool              `json:"inject_python,omitempty"`
	WorkspaceCleaned bool              `json:"workspace_cleaned,omitempty"`
	CleanWorkspace   bool              `json:"clean_workspace,omitempty"`
	NodeReq          string            `json:"node_req"`
	RequireTags      []string          `json:"require_tags"`
	GPUs             int               `json:"gpus"`
	MinVRAMMB        int               `json:"min_vram_mb"`
	MinDiskGB        int               `json:"min_disk_gb"`
	CollectGlob      string            `json:"collect_glob,omitempty"`
	Env              map[string]string `json:"env"`
	Priority         int               `json:"priority"`
	Status           JobStatus         `json:"status"`
	Restarting       bool              `json:"restarting,omitempty"`
	Requeuing        bool              `json:"requeuing,omitempty"`
	SilentCancel     bool              `json:"-"`
	QueueReasons     []QueueReason     `json:"queue_reasons,omitempty"`
	AssignedNode     string            `json:"assigned_node,omitempty"`
	AssignedGPUs     []string          `json:"assigned_gpus"`
	ExecutionID      string            `json:"execution_id,omitempty"`
	Attempt          int               `json:"attempt"`
	MaxRetries       int               `json:"max_retries"`
	RetryBase        int               `json:"-"` // Attempts excluded from the current automatic retry budget.
	ExitCode         *int              `json:"exit_code,omitempty"`
	FailureKind      FailureKind       `json:"failure_kind,omitempty"`
	FailureReason    string            `json:"failure_reason,omitempty"`
	GitCommit        string            `json:"git_commit,omitempty"`
	GitDirty         bool              `json:"git_dirty"`
	SyncSummary      *SyncSummary      `json:"sync_summary,omitempty"`
	OutputDir        string            `json:"output_dir,omitempty"`
	Artifacts        []ArtifactInfo    `json:"artifacts"`
	Progress         *JobProgress      `json:"progress,omitempty"`
	DependsOn        []string          `json:"depends_on,omitempty"`
	StartedAt        int64             `json:"started_at,omitempty"`
	FinishedAt       int64             `json:"finished_at,omitempty"`
	CreatedAt        int64             `json:"created_at"`
	UpdatedAt        int64             `json:"updated_at"`
}

// CancelAcknowledged only suppresses the requested cancellation and its
// blocked dependents. A success or failure racing with cancellation still counts.
func (j *Job) CancelAcknowledged() bool {
	return j.SilentCancel && (j.Status == JobStatusCancelled || j.Status == JobStatusBlocked)
}

// AwaitingDispatch reports whether a job is still queued in the controller
// and has not yet been assigned to a worker execution.
func (j *Job) AwaitingDispatch() bool {
	return j.Status == JobStatusQueued && j.ExecutionID == ""
}

// CancelBatchResponse summarizes the outcome of POST /api/batches/{id}/cancel.
type CancelBatchResponse struct {
	BatchID    string   `json:"batch_id"`
	Cancelled  int      `json:"cancelled"`
	Cancelling int      `json:"cancelling"`
	Collecting int      `json:"collecting,omitempty"`
	Archived   bool     `json:"archived"`
	Errors     []string `json:"errors,omitempty"`
}

// MetricPhase defines the reporting namespace. A missing phase denotes training.
func MetricPhase(phase string) string {
	if phase = strings.ToLower(strings.TrimSpace(phase)); phase == "" {
		return "train"
	}
	return phase
}

// WorkerMetricEntry represents a metric point returned by GET /metrics/{exec_id}.
type WorkerMetricEntry struct {
	*StageProgress
	Config     json.RawMessage    `json:"config,omitempty"`
	Conclusion string             `json:"conclusion,omitempty"`
	Timestamp  int64              `json:"timestamp"`
	Phase      string             `json:"phase,omitempty"`
	Step       *float64           `json:"step,omitempty"`
	Message    string             `json:"message,omitempty"`
	Metrics    map[string]float64 `json:"metrics,omitempty"`
}

// JobMetric represents a single time-series metric data point for a job.
type JobMetric struct {
	Config      json.RawMessage    `json:"config,omitempty"`
	Conclusion  string             `json:"conclusion,omitempty"`
	ExecutionID string             `json:"execution_id,omitempty"`
	ReportIndex int                `json:"-"` // one-based position in the worker's per-execution log
	ID          int64              `json:"id"`
	JobID       string             `json:"job_id"`
	Phase       string             `json:"phase"`
	Step        *float64           `json:"step,omitempty"`
	Message     string             `json:"message,omitempty"`
	Metrics     map[string]float64 `json:"metrics"`
	CreatedAt   int64              `json:"created_at"`
}

// NotifierConfig stores kind-specific configuration for a notifier.
type NotifierConfig struct {
	CommandTemplate string            `json:"command_template,omitempty"`
	URL             string            `json:"url,omitempty"`
	Headers         map[string]string `json:"headers,omitempty"`
	RequireTarget   bool              `json:"require_target,omitempty"`
}

// Notifier represents a configured notification channel preset.
type Notifier struct {
	Name      string         `json:"name"`
	Kind      NotifierKind   `json:"kind"`
	Config    NotifierConfig `json:"config"`
	Enabled   bool           `json:"enabled"`
	CreatedAt int64          `json:"created_at"`
	UpdatedAt int64          `json:"updated_at"`
}

// ValidateTarget checks the current delivery requirements at submission and again at send time.
func (n *Notifier) ValidateTarget(target string) error {
	if !n.Enabled {
		return fmt.Errorf("%w: notifier %q is disabled", ErrInvalidInput, n.Name)
	}
	if n.Config.RequireTarget && target == "" {
		return fmt.Errorf("%w: notifier %q requires a target. Use notifier_ref %q", ErrInvalidInput, n.Name, n.Name+":<target>")
	}
	return nil
}

// NotificationLog tracks one notification from creation through final delivery or expiry.
type NotificationLog struct {
	Archived     bool   `json:"archived"`
	ID           int64  `json:"id"`
	BatchID      string `json:"batch_id,omitempty"`
	JobID        string `json:"job_id,omitempty"`
	NotifierName string `json:"notifier_name,omitempty"`
	EventType    string `json:"event_type"`
	Status       string `json:"status"`
	Payload      string `json:"payload,omitempty"`
	Error        string `json:"error,omitempty"`
	CreatedAt    int64  `json:"created_at"`
}

// --- Worker HTTP Protocol DTOs ---

// WorkerProtocolVersion changes only when the controller and worker can no
// longer exchange requests safely. Zero denotes an undeclared protocol.
const WorkerProtocolVersion = 3

// WorkerHealthResponse is returned by GET /health.
type WorkerHealthResponse struct {
	ProtocolVersion int    `json:"protocol_version"`
	CompletedCount  int    `json:"completed_count"`
	Version         string `json:"version"`
	Hostname        string `json:"hostname"`
	Arch            string `json:"arch"`
	PID             int    `json:"pid"`
	Owner           string `json:"owner,omitempty"`
	DataDir         string `json:"data_dir,omitempty"`
	MaxCPUJobs      int    `json:"max_cpu_jobs,omitempty"`
	RunningCount    int    `json:"running_count,omitempty"`
	QueuedCount     int    `json:"queued_count,omitempty"`
}

// WorkerEnrollRequest exchanges a worker password for a persistent per-client token.
type WorkerEnrollRequest struct {
	Password string `json:"password"`
	ClientID string `json:"client_id"`
	Rotate   bool   `json:"rotate,omitempty"`
}

// WorkerEnrollResponse returns the enrolled owner name and bearer token.
type WorkerEnrollResponse struct {
	Owner string `json:"owner"`
	Token string `json:"token"`
}

// WorkerReorderRequest moves a queued execution within the worker's internal queue.
type WorkerReorderRequest struct {
	Action   string `json:"action"` // "front" | "back" | "up" | "down" | "position"
	Position int    `json:"position,omitempty"`
}

// Target resolves a move in a nonempty queue, clamping at its ends.
func (r WorkerReorderRequest) Target(current, size int) (int, error) {
	switch strings.ToLower(strings.TrimSpace(r.Action)) {
	case "front":
		return 0, nil
	case "back":
		return size - 1, nil
	case "up":
		return max(current-1, 0), nil
	case "down":
		return min(current+1, size-1), nil
	case "position":
		return min(max(r.Position, 0), size-1), nil
	default:
		return 0, fmt.Errorf("%w: action must be front, back, up, down or position", ErrInvalidInput)
	}
}

// WorkerReorderResponse returns the new 0-based queue position of a queued execution.
type WorkerReorderResponse struct {
	ExecutionID   string `json:"execution_id"`
	QueuePosition int    `json:"queue_position"`
}

// ExecutionActivity is a live snapshot of one attempt. Timestamps use the
// worker clock. An absent process sample does not imply a stopped process.
type ExecutionActivity struct {
	SampledAt      int64 `json:"sampled_at,omitempty"`
	LogAt          int64 `json:"log_at,omitempty"`
	CPUAt          int64 `json:"cpu_at,omitempty"`
	ReportAt       int64 `json:"report_at,omitempty"`
	ProcessSampled bool  `json:"process_sampled,omitempty"`
	Stopped        bool  `json:"stopped,omitempty"`
	BlockedSince   int64 `json:"blocked_since,omitempty"`

	VRAMOverLimit *VRAMTrip `json:"vram_over_limit,omitempty"`
}

// WorkerExecSummary describes a queued, running, or completed-unacked execution on the worker.
type WorkerExecSummary struct {
	Activity        *ExecutionActivity `json:"activity,omitempty"`
	ExecutionID     string             `json:"execution_id"`
	JobID           string             `json:"job_id"`
	BatchID         string             `json:"batch_id"`
	JobName         string             `json:"job_name"`
	Owner           string             `json:"owner,omitempty"`
	GPUs            []string           `json:"gpus,omitempty"`
	Status          string             `json:"status"` // "queued" | "running" | "completed"
	QueuePosition   int                `json:"queue_position,omitempty"`
	StartedAt       int64              `json:"started_at"`
	FinishedAt      int64              `json:"finished_at,omitempty"`
	ExitCode        *int               `json:"exit_code,omitempty"`
	Signal          string             `json:"signal,omitempty"`
	VRAMTrip        *VRAMTrip          `json:"vram_trip,omitempty"`
	OOMSuspect      bool               `json:"oom_suspected,omitempty"`
	WriteRestricted bool               `json:"write_restricted,omitempty"`
	Cancelled       bool               `json:"cancelled,omitempty"`
	OutputDir       string             `json:"output_dir"`
}

// WorkerStatusResponse is returned by GET /status.
type WorkerStatusResponse struct {
	StorageID     string `json:"storage_id"`
	WorkerTime    int64  `json:"worker_time"`
	GPUProbeError string `json:"gpu_probe_error,omitempty"`
	GPUSampledAt  int64  `json:"gpu_sampled_at,omitempty"`

	GPUs        []GPUInfo           `json:"gpus"`
	DiskFreeGB  float64             `json:"disk_free_gb"`
	DiskTotalGB float64             `json:"disk_total_gb"`
	CPUPercent  float64             `json:"cpu_percent"`
	MemUsedMB   int                 `json:"mem_used_mb"`
	MemTotalMB  int                 `json:"mem_total_mb"`
	OSInfo      string              `json:"os_info,omitempty"`
	Hostname    string              `json:"hostname,omitempty"`
	Running     []WorkerExecSummary `json:"running"`
	Queued      []WorkerExecSummary `json:"queued,omitempty"`
	Completed   []WorkerExecSummary `json:"completed"`
}

// WorkerExecRequest is the payload for POST /exec.
type WorkerExecRequest struct {
	VRAMGuard               *VRAMGuard         `json:"vram_guard,omitempty"`
	ReportSignificantDigits int                `json:"report_significant_digits"`
	References              []ExternalResource `json:"references,omitempty"`
	ResourceRoot            string             `json:"resource_root,omitempty"`
	Project                 string             `json:"project,omitempty"`
	StorageID               string             `json:"storage_id"`
	InjectPython            bool               `json:"inject_python,omitempty"`
	RestrictWrites          bool               `json:"restrict_writes,omitempty"`

	ExecutionID  string            `json:"execution_id"`
	JobID        string            `json:"job_id"`
	BatchID      string            `json:"batch_id"`
	JobName      string            `json:"job_name"`
	NodeID       string            `json:"node_id,omitempty"`
	Attempt      int               `json:"attempt,omitempty"`
	Command      []string          `json:"command"`
	WorkDir      string            `json:"work_dir"`
	Env          map[string]string `json:"env,omitempty"`
	GPUs         []string          `json:"gpus,omitempty"`
	OutputDir    string            `json:"output_dir"`
	ArtifactsDir string            `json:"artifacts_dir,omitempty"`
	DepOutputs   map[string]string `json:"dep_outputs,omitempty"`
}

// WorkerExecResponse is returned by POST /exec.
type WorkerExecResponse struct {
	ExecutionID   string `json:"execution_id"`
	Status        string `json:"status,omitempty"` // "queued" | "running"
	QueuePosition int    `json:"queue_position,omitempty"`
	PID           int    `json:"pid"`
	StartedAt     int64  `json:"started_at"`
}

// WorkerLogsResponse is returned by GET /logs/{exec_id}.
type WorkerLogsResponse struct {
	Data       string `json:"data"`
	NextOffset int64  `json:"next_offset"`
	EOF        bool   `json:"eof"`
}

// WorkerFileEntry describes a file or directory in GET /files/{exec_id}?list=1.
type WorkerFileEntry struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	IsDir     bool   `json:"is_dir"`
	SizeBytes int64  `json:"size_bytes"`
	ModTime   int64  `json:"mod_time"`
}

// WorkerFilesListResponse is returned by GET /files/{exec_id}?list=1.
type WorkerFilesListResponse struct {
	Path    string            `json:"path"`
	Entries []WorkerFileEntry `json:"entries"`
}

// WorkerReportRequest is posted by job subprocesses to POST /report/{exec_id}.
type WorkerReportRequest struct {
	*StageProgress
	Config     json.RawMessage    `json:"config,omitempty"`
	Conclusion string             `json:"conclusion,omitempty"`
	Phase      string             `json:"phase,omitempty"`
	Step       *float64           `json:"step,omitempty"`
	Message    string             `json:"message,omitempty"`
	Metrics    map[string]float64 `json:"metrics,omitempty"`
}

// FailureKind is stable across localized explanations. Log evidence alone
// cannot distinguish a sandbox denial from ordinary filesystem permissions.
type FailureKind string

const (
	FailureExit             FailureKind = "exit_code"
	FailureVRAMGuard        FailureKind = "vram_guard"
	FailureOOM              FailureKind = "oom_suspected"
	FailureWriteRestriction FailureKind = "write_restriction_suspected"
	FailureSync             FailureKind = "sync_failed"
	FailureAdmission        FailureKind = "admission_failed"
	FailureWorkerLost       FailureKind = "worker_lost"
	FailureDependency       FailureKind = "dependency_failed"
	WriteRestrictedReason               = "possible write restriction: check filesystem permissions and allowed output, temp and resource directories"
)

// WorkerExitInfo is persisted to exit.json upon subprocess completion.
type WorkerExitInfo struct {
	ExecutionID     string    `json:"execution_id"`
	ExitCode        int       `json:"exit_code"`
	Signal          string    `json:"signal,omitempty"`
	VRAMTrip        *VRAMTrip `json:"vram_trip,omitempty"`
	OOMSuspected    bool      `json:"oom_suspected"`
	WriteRestricted bool      `json:"write_restricted,omitempty"`
	Cancelled       bool      `json:"cancelled"`
	Error           string    `json:"error,omitempty"`
	FinishedAt      int64     `json:"finished_at"`
}

// SyncFileMeta describes a single file's metadata for incremental workspace sync.
type SyncFileMeta struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Mode   uint32 `json:"mode"`
}

// SyncPlanRequest is sent to POST /sync/plan.
type SyncPlanRequest struct {
	ResourceRoot string         `json:"resource_root,omitempty"`
	DestDir      string         `json:"dest_dir"`
	Files        []SyncFileMeta `json:"files"`
	DeleteExtra  bool           `json:"delete_extra"`
	Reset        bool           `json:"reset,omitempty"`
}

// SyncPlanResponse is returned by POST /sync/plan.
type SyncPlanResponse struct {
	NeedUpload []string `json:"need_upload"`
	ToDelete   []string `json:"to_delete"`
}

// NowUnix returns the current UTC Unix timestamp in seconds.
func NowUnix() int64 {
	return time.Now().UTC().Unix()
}
