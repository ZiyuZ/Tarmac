package store

const schemaV20 = `
ALTER TABLE jobs ADD COLUMN failure_kind TEXT NOT NULL DEFAULT '';
ALTER TABLE job_attempts ADD COLUMN failure_kind TEXT NOT NULL DEFAULT '';
DROP INDEX IF EXISTS idx_jobs_batch;
CREATE INDEX IF NOT EXISTS idx_jobs_batch_order ON jobs(batch_id, priority DESC, created_at, id);
`

const metricSourceIndex = `CREATE UNIQUE INDEX IF NOT EXISTS idx_job_metric_source
    ON job_metrics(job_id, execution_id, report_index);`

const notificationArchiveIndex = `CREATE INDEX IF NOT EXISTS idx_notification_logs_archive
    ON notification_logs(archived, id);`

const jobAttemptsSchema = `
CREATE TABLE job_attempts (
	job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
	attempt INTEGER NOT NULL,
	execution_id TEXT NOT NULL,
	status TEXT NOT NULL,
	assigned_node TEXT NOT NULL,
	exit_code INTEGER,
	failure_reason TEXT NOT NULL,
	started_at INTEGER NOT NULL,
	finished_at INTEGER NOT NULL,
	PRIMARY KEY (job_id, attempt)
);
`

// Archive age starts at migration for old rows. updated_at may predate the
// archive or reflect a notification, so it cannot authorize deletion.
const purgeSchema = `
ALTER TABLE batches ADD COLUMN archived_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE batches ADD COLUMN archive_token TEXT NOT NULL DEFAULT '';
ALTER TABLE batches ADD COLUMN purge_pending INTEGER NOT NULL DEFAULT 0;
ALTER TABLE batches ADD COLUMN purge_error TEXT NOT NULL DEFAULT '';
UPDATE batches SET archived_at=unixepoch(), archive_token=hex(randomblob(16)) WHERE archived=1;
ALTER TABLE job_attempts ADD COLUMN output_removed INTEGER NOT NULL DEFAULT 0;
ALTER TABLE job_attempts ADD COLUMN output_dir TEXT NOT NULL DEFAULT '';
UPDATE job_attempts AS a SET output_dir=j.output_dir FROM jobs AS j
 WHERE j.id=a.job_id AND j.assigned_node=a.assigned_node AND j.execution_id=a.execution_id;
`

const storageSchema = `
ALTER TABLE jobs ADD COLUMN storage_id TEXT NOT NULL DEFAULT '';
ALTER TABLE job_attempts ADD COLUMN storage_id TEXT NOT NULL DEFAULT '';
`

// Only nodes known to be connected or starting opt into restoration.
// Offline is ambiguous for older rows and can mean a deliberate stop.
const nodeConnectionSchema = `
ALTER TABLE nodes ADD COLUMN auto_connect INTEGER NOT NULL DEFAULT 0;
UPDATE nodes SET auto_connect=1 WHERE enabled=1 AND status IN ('online','starting');
CREATE INDEX IF NOT EXISTS idx_node_usage_time ON node_usage(created_at);
`

const batchRetentionSchema = `
ALTER TABLE batches ADD COLUMN ttl_sec INTEGER NOT NULL DEFAULT 0;
ALTER TABLE batches ADD COLUMN expires_at INTEGER NOT NULL DEFAULT 0;
`

const batchPrioritySchema = `ALTER TABLE batches ADD COLUMN priority INTEGER NOT NULL DEFAULT 0;`

const storageSnapshotsSchema = `
CREATE TABLE IF NOT EXISTS storage_snapshots (
	node_id TEXT PRIMARY KEY,
	scanned_at INTEGER NOT NULL,
	stale INTEGER NOT NULL DEFAULT 0,
	snapshot_json TEXT NOT NULL
);
`

const batchPauseSchema = `ALTER TABLE batches ADD COLUMN paused INTEGER NOT NULL DEFAULT 0;`

const resourceSchema = `ALTER TABLE nodes ADD COLUMN resource_root TEXT NOT NULL DEFAULT '';`

const externalResourceSchema = `
CREATE TABLE external_resources (
	node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
	project TEXT NOT NULL,
	name TEXT NOT NULL,
	path TEXT NOT NULL,
	token TEXT NOT NULL,
	PRIMARY KEY (node_id, project, name)
);
`

const schemaSQL = `
CREATE TABLE IF NOT EXISTS nodes (
	id TEXT PRIMARY KEY,
	kind TEXT NOT NULL,
	worker_url TEXT DEFAULT '',
	ssh_host TEXT DEFAULT '',
	ssh_user TEXT DEFAULT '',
	ssh_port INTEGER DEFAULT 22,
	auth_mode TEXT DEFAULT 'key',
	password_enc TEXT DEFAULT '',
	work_root TEXT NOT NULL,
	data_dir TEXT NOT NULL,
	nvidia_smi TEXT DEFAULT 'nvidia-smi',
	priority INTEGER DEFAULT 0,
	is_default INTEGER DEFAULT 0,
	enabled INTEGER DEFAULT 1,
	paused INTEGER DEFAULT 0,
	tags_json TEXT DEFAULT '[]',
	env_json TEXT DEFAULT '{}',
	token TEXT NOT NULL,
	worker_port INTEGER DEFAULT 0,
	status TEXT DEFAULT 'offline',
	last_error TEXT DEFAULT '',
	last_seen_at INTEGER DEFAULT 0,
	gpu_snapshot_json TEXT DEFAULT '[]',
	cpu_percent REAL DEFAULT 0,
	mem_used_mb INTEGER DEFAULT 0,
	mem_total_mb INTEGER DEFAULT 0,
	disk_free_gb REAL DEFAULT 0,
	disk_total_gb REAL DEFAULT 0,
	os_info TEXT DEFAULT '',
	hostname TEXT DEFAULT '',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS batches (
	id TEXT PRIMARY KEY,
	project_dir TEXT DEFAULT '',
	on_failure TEXT DEFAULT 'continue',
	notify_on TEXT DEFAULT 'smart',
	notifier_ref TEXT DEFAULT '',
	notify_debounce_sec INTEGER DEFAULT 30,
	summary_cursor_at INTEGER DEFAULT 0,
	archived INTEGER DEFAULT 0,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS jobs (
	id TEXT PRIMARY KEY,
	batch_id TEXT NOT NULL REFERENCES batches(id) ON DELETE CASCADE,
	name TEXT NOT NULL,
	command_json TEXT NOT NULL,
	work_dir TEXT DEFAULT '',
	clean_workspace INTEGER DEFAULT 0,
 inject_python INTEGER NOT NULL DEFAULT 0,
	node_req TEXT DEFAULT 'auto',
	require_tags_json TEXT DEFAULT '[]',
	gpus INTEGER DEFAULT 1,
	min_vram_mb INTEGER DEFAULT 0,
	min_disk_gb INTEGER DEFAULT 0,
	collect_glob TEXT DEFAULT '',
	env_json TEXT DEFAULT '{}',
	priority INTEGER DEFAULT 0,
	status TEXT NOT NULL DEFAULT 'queued',
	assigned_node TEXT DEFAULT '',
	assigned_gpus_json TEXT DEFAULT '[]',
	execution_id TEXT DEFAULT '',
	attempt INTEGER DEFAULT 0,
	max_retries INTEGER DEFAULT 1,
	silent_cancel INTEGER NOT NULL DEFAULT 0,
	exit_code INTEGER,
	failure_reason TEXT DEFAULT '',
	git_commit TEXT DEFAULT '',
	git_dirty INTEGER DEFAULT 0,
	git_diff TEXT DEFAULT '',
	sync_summary_json TEXT DEFAULT '',
	output_dir TEXT DEFAULT '',
	artifacts_json TEXT DEFAULT '[]',
	progress_json TEXT DEFAULT '{}',
	started_at INTEGER DEFAULT 0,
	finished_at INTEGER DEFAULT 0,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	UNIQUE(batch_id, name)
);

CREATE INDEX IF NOT EXISTS idx_jobs_batch ON jobs(batch_id);
CREATE INDEX IF NOT EXISTS idx_jobs_status ON jobs(status);

` + jobAttemptsSchema + `
CREATE TABLE IF NOT EXISTS job_deps (
	job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
	depends_on_job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
	PRIMARY KEY (job_id, depends_on_job_id)
);

CREATE INDEX IF NOT EXISTS idx_job_deps_dep ON job_deps(depends_on_job_id);

CREATE TABLE IF NOT EXISTS job_metrics (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
	execution_id TEXT,
	report_index INTEGER,
	phase TEXT DEFAULT 'train',
	step REAL,
	message TEXT DEFAULT '',
	metrics_json TEXT NOT NULL,
	config_json TEXT NOT NULL DEFAULT '',
	conclusion TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_job_metrics_job ON job_metrics(job_id, id);
` + metricSourceIndex + `

CREATE TABLE IF NOT EXISTS notifiers (
	name TEXT PRIMARY KEY,
	kind TEXT NOT NULL,
	config_json TEXT NOT NULL,
	enabled INTEGER DEFAULT 1,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS notification_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	batch_id TEXT DEFAULT '',
	job_id TEXT DEFAULT '',
	notifier_name TEXT DEFAULT '',
	event_type TEXT NOT NULL,
	status TEXT NOT NULL,
	payload TEXT DEFAULT '',
	error TEXT DEFAULT '',
	created_at INTEGER NOT NULL,
	archived INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_notification_logs_batch ON notification_logs(batch_id, id);
` + notificationArchiveIndex + `

CREATE TABLE IF NOT EXISTS node_usage (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	node_id TEXT NOT NULL,
	cpu_percent REAL DEFAULT 0,
	mem_used_mb INTEGER DEFAULT 0,
	mem_total_mb INTEGER DEFAULT 0,
	gpu_util_avg REAL DEFAULT 0,
	vram_used_mb INTEGER DEFAULT 0,
	vram_total_mb INTEGER DEFAULT 0,
	created_at INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_node_usage_node_time ON node_usage(node_id, created_at);

CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL,
	updated_at INTEGER NOT NULL
);
`

// The jobs row holds the current revision. Only superseded configurations
// need a snapshot. Before editing was supported, every attempt used revision 1.
const jobRevisionSchema = `
ALTER TABLE jobs ADD COLUMN config_revision INTEGER NOT NULL DEFAULT 1;
ALTER TABLE job_attempts ADD COLUMN config_revision INTEGER NOT NULL DEFAULT 1;
CREATE TABLE job_revisions (
    job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
    revision INTEGER NOT NULL,
    changed_at INTEGER NOT NULL,
    config_json TEXT NOT NULL,
    PRIMARY KEY (job_id, revision)
);
`

// Before retry limits were editable, every revision used the job's limit.
// A missing live revision follows the last snapshot. Legacy executions
// without a revision predate editing and belong to the initial submission.
const retrySchema = `
ALTER TABLE jobs ADD COLUMN retry_base INTEGER NOT NULL DEFAULT 0;
-- An active batch can now be previewed for deletion if every job is cancelled.
UPDATE batches SET archive_token = hex(randomblob(16)) WHERE archived = 0;
UPDATE jobs SET config_revision = 1 + coalesce((
    SELECT max(revision) FROM job_revisions WHERE job_id = jobs.id
), 0) WHERE coalesce(config_revision, 0) < 1;
UPDATE job_attempts SET config_revision = 1 WHERE coalesce(config_revision, 0) < 1;
UPDATE job_revisions AS r SET config_json = json_insert(r.config_json, '$.max_retries', j.max_retries)
    FROM jobs AS j WHERE r.job_id = j.id;
`

// Before v16 these settings could not be edited. Snapshot their stored values
// before a later edit can change them. Never infer missing job directories
// from a batch: doing so would rewrite the record of what actually ran.
const workspaceSchema = `
ALTER TABLE jobs ADD COLUMN workspace_cleaned INTEGER NOT NULL DEFAULT 0;
UPDATE job_revisions AS r SET config_json=json_insert(r.config_json,
 '$.work_dir', j.work_dir, '$.clean_workspace', json(iif(j.clean_workspace,'true','false')),
 '$.inject_python', json(iif(j.inject_python,'true','false')), '$.collect_glob',j.collect_glob,
 '$.depends_on',json((SELECT json_group_array(depends_on_job_id ORDER BY depends_on_job_id)
     FROM job_deps WHERE job_id=j.id)))
 FROM jobs j WHERE j.id=r.job_id;
UPDATE jobs SET sync_summary_json=json_remove(json_set(sync_summary_json,
 '$.source_dir', work_dir,
 '$.mode',CASE
   WHEN status='syncing' OR failure_reason LIKE 'sync failed:%'
     OR failure_reason LIKE 'clean_workspace cannot%' THEN NULL
   WHEN work_dir='' THEN 'no_work_dir'
   WHEN json_extract(sync_summary_json,'$.skipped_local') THEN 'local'
   ELSE 'synced' END),'$.skipped_local')
 WHERE json_valid(sync_summary_json) AND sync_summary_json NOT IN ('null','{}');
`
