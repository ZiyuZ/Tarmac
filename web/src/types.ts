export type NodeKind = 'local' | 'ssh' | 'direct';
export type AuthMode = 'key' | 'password';
export type NodeStatus = 'online' | 'offline' | 'starting' | 'error';

export type JobStatus =
  | 'queued'
  | 'syncing'
  | 'running'
  | 'collecting'
  | 'succeeded'
  | 'failed'
  | 'cancelled'
  | 'blocked';

export type BatchFailurePolicy = 'continue' | 'stop_batch';
export type NotifyPolicy = 'smart' | 'batch_only' | 'every_job' | 'failure_only' | 'none';
export type NotifierKind = 'command' | 'webhook';

export interface GPUInfo {
  index: number;
  uuid: string;
  name: string;
  memory_total_mb: number;
  memory_free_mb: number;
  memory_used_mb: number;
  utilization: number;
  external_busy: boolean;
  vram_capacity_pending?: boolean;
  assigned_job_id?: string;
}

export interface ExecutionActivity {
  sampled_at?: number;
  log_at?: number;
  cpu_at?: number;
  report_at?: number;
  process_sampled?: boolean;
  stopped?: boolean;
  blocked_since?: number;
  vram_over_limit?: { gpu: number; used_mb: number; total_mb: number; percent: number; seconds: number };
}

export interface Node {
  execution_activity?: Record<string, ExecutionActivity>;
  id: string;
  kind: NodeKind;
  worker_url?: string;
  ssh_host?: string;
  ssh_user?: string;
  ssh_port: number;
  auth_mode: AuthMode;
  work_root: string;
  resource_root?: string;
  data_dir: string;
  nvidia_smi: string;
  priority: number;
  is_default: boolean;
  enabled: boolean;
  paused: boolean;
  auto_connect: boolean;
  tags: string[];
  env: Record<string, string>;
  worker_port: number;
  status: NodeStatus;
  last_error?: string;
  last_seen_at?: number;
  cpu_percent?: number;
  mem_used_mb?: number;
  mem_total_mb?: number;
  disk_free_gb?: number;
  disk_total_gb?: number;
  os_info?: string;
  hostname?: string;
  gpu_probe_error?: string;
  gpu_sampled_at?: number;
  gpu_snapshot: GPUInfo[];
  created_at: number;
  updated_at: number;
}

export interface NodeUsagePoint {
  id: number;
  node_id: string;
  cpu_percent: number;
  mem_used_mb: number;
  mem_total_mb: number;
  gpu_util_avg: number;
  vram_used_mb: number;
  vram_total_mb: number;
  created_at: number;
}

export interface NodePayload {
  id: string;
  kind: NodeKind;
  worker_url?: string;
  token?: string;
  rotate_token?: boolean;
  ssh_host?: string;
  ssh_user?: string;
  ssh_port?: number;
  auth_mode?: AuthMode;
  password?: string;
  work_root?: string;
  resource_root?: string;
  data_dir?: string;
  nvidia_smi?: string;
  priority?: number;
  is_default?: boolean;
  enabled?: boolean;
  tags?: string[];
  env?: Record<string, string>;
  worker_port?: number;
}

export interface PurgeResult {
  force_token?: string;
  history_gaps?: { job_id: string; name: string; attempts: number; recorded: number }[];
  id: string;
  status: 'preview' | 'deleted' | 'pending' | 'blocked';
  bytes: number;
  token?: string;
  error?: string;
}

export interface PurgeResponse {
  batches: PurgeResult[];
}

export interface Batch {
  ttl_sec?: number;
  expires_at?: number;
  paused?: boolean;
  archived_at?: number;
  purge_pending?: boolean;
  purge_error?: string;
  id: string;
  project_dir?: string;
  priority?: number;
  on_failure: BatchFailurePolicy;
  notify_on: NotifyPolicy;
  notifier_ref?: string;
  notify_debounce_sec: number;
  summary_cursor_at: number;
  archived: boolean;
  created_at: number;
  updated_at: number;
}

export type BatchConfig = Required<Pick<Batch,
  'project_dir' | 'priority' | 'on_failure' | 'notify_on' | 'notifier_ref' | 'notify_debounce_sec' | 'ttl_sec'
>>;
export type BatchPatch = Partial<BatchConfig> & { expected: BatchConfig };

export interface JobProgress {
  stage?: string;
  stage_index?: number;
  current?: number;
  total?: number;
  percent?: number;
  stage_eta_sec?: number;
  updated_at?: number;
  advanced_at?: number;
  interval_sec?: number;
}

export interface ArtifactInfo {
  path: string;
  size_bytes: number;
}

export interface SyncSummary {
  uploaded?: string[];
  deleted?: string[];
  mode?: 'synced' | 'local' | 'no_work_dir';
  source_dir?: string;
  target_dir?: string;
}

export interface EnvPair {
  key: string;
  value: string;
}

export interface JobConfig {
  command: string[];
  work_dir?: string;
  clean_workspace?: boolean;
  inject_python?: boolean;
  collect_glob?: string;
  depends_on?: string[];
  env: Record<string, string>;
  node: string;
  require_tags: string[];
  gpus: number;
  min_vram_mb: number;
  min_disk_gb: number;
  max_retries: number;
}

export interface JobRevision {
  revision: number;
  created_at: number;
  config: JobConfig;
  attempts: number[];
}

export interface JobPatch extends Partial<JobConfig> {
  expected_status: JobStatus;
  expected_revision: number;
  expected_attempt: number;
}

export type FailureKind = 'exit_code' | 'vram_guard' | 'oom_suspected' | 'write_restriction_suspected' | 'sync_failed'
  | 'admission_failed' | 'worker_lost' | 'dependency_failed';

export interface Job extends Omit<JobConfig, 'node'> {
  config_revision: number;
  id: string;
  batch_id: string;
  name: string;
  node_req: string;
  workspace_cleaned?: boolean;
  priority: number;
  status: JobStatus;
  restarting?: boolean;
  requeuing?: boolean;
  queue_reasons?: { code: string; node?: string; detail?: string }[];
  assigned_node?: string;
  assigned_gpus: string[];
  execution_id?: string;
  attempt: number;
  exit_code?: number;
  failure_kind?: FailureKind;
  failure_reason?: string;
  git_commit?: string;
  git_dirty: boolean;
  output_dir?: string;
  artifacts: ArtifactInfo[];
  sync_summary?: SyncSummary;
  progress?: JobProgress;
  started_at?: number;
  finished_at?: number;
  created_at: number;
  updated_at: number;
}

export type ArchiveEntry = Pick<Job, 'id' | 'name' | 'batch_id' | 'status' | 'attempt' | 'execution_id'> & { match?: boolean };

export interface JobAttempt {
  config_revision?: number;
  attempt: number;
  execution_id?: string;
  status?: JobStatus;
  assigned_node?: string;
  exit_code?: number;
  failure_kind?: FailureKind;
  failure_reason?: string;
  started_at?: number;
  finished_at?: number;
  log_available: boolean;
}

interface BatchOptions {
  ttl_sec?: number;
  batch_id?: string;
  project_dir?: string;
  priority?: number;
  on_failure?: BatchFailurePolicy;
  notify_on?: NotifyPolicy;
  notifier_ref?: string;
  notify_debounce_sec?: number;
}

export interface JobSubmission extends Partial<JobConfig> {
  command: string[];
  name?: string;
  priority?: number;
}

export interface CreateJobRequest extends JobSubmission, BatchOptions {}

export interface SubmitBatchRequest extends BatchOptions {
  jobs: JobSubmission[];
}

export interface CancelBatchResponse {
  batch_id: string;
  cancelled: number;
  cancelling: number;
  collecting?: number;
  archived: boolean;
  errors?: string[];
}

export interface ReportMetadata {
  config?: Record<string, unknown>;
  conclusion?: string;
}

export interface JobMetric extends ReportMetadata {
  execution_id?: string;
  id: number;
  job_id: string;
  phase: string;
  step?: number;
  message?: string;
  metrics: Record<string, number>;
  created_at: number;
}

export interface MetricSample {
  value: number;
  epoch?: number;
  step?: number;
}

export interface BatchMetricsSummaryRow extends ReportMetadata {
  duration_sec?: number;
  job_id: string;
  job_name: string;
  status: JobStatus;
  node?: string;
  phase_metrics: Record<string, Record<string, MetricSample>>;
}

export interface BatchMetricsSummary {
  batch_id: string;
  rows: BatchMetricsSummaryRow[];
}

export interface NodeTestResult {
  ok: boolean;
  arch?: string;
  gpu_count?: number;
  disk_free_gb?: number;
  latency_ms?: number;
  resolved_ssh?: string;
  error?: string;
}

export interface WorkerLogsResponse {
  data: string;
  next_offset: number;
  eof: boolean;
}

export interface WorkerFileEntry {
  name: string;
  path: string;
  is_dir: boolean;
  size_bytes: number;
  mod_time: number;
}

export interface WorkerFilesListResponse {
  path: string;
  entries: WorkerFileEntry[];
}

export interface NotifierConfig {
  command_template?: string;
  url?: string;
  headers?: Record<string, string>;
  require_target?: boolean;
}

export interface Notifier {
  name: string;
  kind: NotifierKind;
  config: NotifierConfig;
  enabled: boolean;
  created_at?: number;
  updated_at?: number;
}

export interface NotificationLog {
  archived: boolean;
  id: number;
  batch_id?: string;
  job_id?: string;
  notifier_name?: string;
  event_type: string;
  status: 'sent' | 'pending' | 'expired' | 'skipped' | 'failed';
  payload?: string;
  error?: string;
  created_at: number;
}

export interface JobProgressEvent {
  job_id: string;
  batch_id: string;
  execution_id: string;
  progress: JobProgress;
}

export interface MetricFocusPrefs {
  favorites: string[];
  primary?: { id: string; goal: 'min' | 'max' };
}

export interface SavedFilter {
  tab: 'archived' | 'active';
  status: JobStatus | 'all';
  search: string;
}

export const palettes = {
  default: { light: 'paper', dark: 'slate' },
  tokyo: { light: 'tokyo-day', dark: 'tokyo-night' },
  one: { light: 'one-light', dark: 'one-dark' },
} as const;

export interface UISettings {
  theme: 'light' | 'dark';
  palette: keyof typeof palettes;
  lang: 'auto' | 'en' | 'zh-CN';
  metricsView: 'chart' | 'table';
  metricsTransposed: boolean;
  comparisonTransposed: boolean;
  layout: 'auto' | 'overlay' | 'split';
  metricDecimals: number;
  emaEnabled: boolean;
  emaAlpha: number;
  sort: { key: string; ascending: boolean };
  projects: Record<string, MetricFocusPrefs>;
  filters: SavedFilter[];
}

export type SettingsPatch = Partial<Omit<SystemSettings, 'ui' | 'vram_guard'>> & {
  ui?: Partial<UISettings>;
  vram_guard?: Partial<SystemSettings['vram_guard']>;
};

export interface SystemSettings {
  report_significant_digits: number;
  ui: UISettings;
  usage_sample_interval_sec: number;
  usage_retention_hours: number;
  auto_purge_days: 0 | 7 | 30 | 90;
  auto_archive_hours: 0 | 24 | 72 | 168;
  default_max_retries: number;
  default_on_failure: BatchFailurePolicy;
  cancel_grace_seconds: number;
  external_gpu_busy_percent: number;
  vram_guard: { enabled: boolean; percent: number; seconds: number; pause_batch: boolean };
  default_notify_on: NotifyPolicy;
  notify_on_web_cancel: boolean;
  notify_ttl_minutes: number;
  default_notify_debounce_sec: number;
  artifact_max_mb: number;
  restrict_writes: boolean;
}

export interface StorageJob {
  job_id: string;
  batch_id: string;
  name: string;
  project: string;
  status: JobStatus;
  archived: boolean;
  bytes: number;
  logs_bytes?: number;
  artifacts_bytes?: number;
  error?: string;
}

export interface StorageResource {
  scope: 'project' | 'shared' | 'external';
  project: string;
  name: string;
  is_dir?: boolean;
  bytes: number;
  error?: string;
}

export interface StorageSnapshot {
  node: string;
  scanned_at: number;
  stale?: boolean;
  jobs: StorageJob[];
  resources: StorageResource[];
  external_scanned: boolean;
  errors?: Partial<Record<StorageResource['scope'], string>>;
}
