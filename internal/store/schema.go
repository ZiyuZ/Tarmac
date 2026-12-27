package store

const schemaSQL = `
CREATE TABLE IF NOT EXISTS nodes (
	id TEXT PRIMARY KEY,
	kind TEXT NOT NULL,
	worker_url TEXT DEFAULT '',
	ssh_host TEXT DEFAULT '',
	ssh_user TEXT DEFAULT '',
	ssh_port INTEGER DEFAULT 22,
	work_root TEXT NOT NULL,
	resource_root TEXT NOT NULL DEFAULT '',
	data_dir TEXT NOT NULL,
	nvidia_smi TEXT DEFAULT 'nvidia-smi',
	priority INTEGER DEFAULT 0,
	is_default INTEGER DEFAULT 0,
	enabled INTEGER DEFAULT 1,
	paused INTEGER DEFAULT 0,
	auto_connect INTEGER NOT NULL DEFAULT 0,
	tags_json TEXT DEFAULT '[]',
	extra_disk_paths_json TEXT NOT NULL DEFAULT '[]',
	disk_guard_min_free_gb INTEGER NOT NULL DEFAULT 0,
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

CREATE TABLE IF NOT EXISTS external_resources (
	node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
	project TEXT NOT NULL,
	name TEXT NOT NULL,
	path TEXT NOT NULL,
	PRIMARY KEY (node_id, project, name)
);

CREATE TABLE IF NOT EXISTS batches (
	id TEXT PRIMARY KEY,
	project_dir TEXT DEFAULT '',
	priority INTEGER NOT NULL DEFAULT 0,
	on_failure TEXT DEFAULT 'continue',
	notify_on TEXT DEFAULT 'smart',
	notifier_ref TEXT DEFAULT '',
	notify_debounce_sec INTEGER DEFAULT 30,
	archived INTEGER DEFAULT 0,
	archived_at INTEGER NOT NULL DEFAULT 0,
	purge_pending INTEGER NOT NULL DEFAULT 0,
	purge_error TEXT NOT NULL DEFAULT '',
	paused INTEGER NOT NULL DEFAULT 0,
	ttl_sec INTEGER NOT NULL DEFAULT 0,
	expires_at INTEGER NOT NULL DEFAULT 0,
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
	workspace_cleaned INTEGER NOT NULL DEFAULT 0,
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
	retry_base INTEGER NOT NULL DEFAULT 0,
	silent_cancel INTEGER NOT NULL DEFAULT 0,
	exit_code INTEGER,
	failure_reason TEXT DEFAULT '',
	failure_kind TEXT NOT NULL DEFAULT '',
	git_commit TEXT DEFAULT '',
	git_dirty INTEGER DEFAULT 0,
	sync_summary_json TEXT DEFAULT '',
	output_dir TEXT DEFAULT '',
	artifacts_json TEXT DEFAULT '[]',
	progress_json TEXT DEFAULT '{}',
	config_revision INTEGER NOT NULL DEFAULT 1,
	started_at INTEGER DEFAULT 0,
	finished_at INTEGER DEFAULT 0,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	UNIQUE(batch_id, name)
);

CREATE INDEX IF NOT EXISTS idx_jobs_batch_order ON jobs(batch_id, priority DESC, created_at, id);
CREATE INDEX IF NOT EXISTS idx_jobs_status ON jobs(status);

CREATE TABLE IF NOT EXISTS job_attempts (
	job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
	attempt INTEGER NOT NULL,
	execution_id TEXT NOT NULL,
	status TEXT NOT NULL,
	assigned_node TEXT NOT NULL,
	exit_code INTEGER,
	failure_reason TEXT NOT NULL,
	failure_kind TEXT NOT NULL DEFAULT '',
	started_at INTEGER NOT NULL,
	finished_at INTEGER NOT NULL,
	output_dir TEXT NOT NULL DEFAULT '',
	output_removed INTEGER NOT NULL DEFAULT 0,
	config_revision INTEGER NOT NULL DEFAULT 1,
	PRIMARY KEY (job_id, attempt)
);

CREATE TABLE IF NOT EXISTS job_revisions (
	job_id TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
	revision INTEGER NOT NULL,
	changed_at INTEGER NOT NULL,
	config_json TEXT NOT NULL,
	PRIMARY KEY (job_id, revision)
);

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
CREATE UNIQUE INDEX IF NOT EXISTS idx_job_metric_source ON job_metrics(job_id, execution_id, report_index);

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
	target TEXT NOT NULL DEFAULT '',
	event_type TEXT NOT NULL,
	status TEXT NOT NULL,
	attempts INTEGER NOT NULL DEFAULT 0,
	next_retry_at INTEGER NOT NULL DEFAULT 0,
	payload TEXT DEFAULT '',
	error TEXT DEFAULT '',
	created_at INTEGER NOT NULL,
	archived INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_notification_logs_batch ON notification_logs(batch_id, id);
CREATE INDEX IF NOT EXISTS idx_notification_logs_archive ON notification_logs(archived, id);
CREATE INDEX IF NOT EXISTS idx_notifications_pending ON notification_logs(next_retry_at, id) WHERE status = 'pending';

CREATE TABLE IF NOT EXISTS notification_receipts (
	log_id INTEGER NOT NULL REFERENCES notification_logs(id) ON DELETE CASCADE,
	batch_id TEXT NOT NULL,
	job_id TEXT NOT NULL,
	attempt INTEGER NOT NULL,
	execution_id TEXT NOT NULL,
	status TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_notification_receipts_lookup
	ON notification_receipts(batch_id, job_id, attempt, execution_id, status);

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
CREATE INDEX IF NOT EXISTS idx_node_usage_time ON node_usage(created_at);

CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL,
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS storage_snapshots (
	node_id TEXT PRIMARY KEY,
	scanned_at INTEGER NOT NULL,
	stale INTEGER NOT NULL DEFAULT 0,
	snapshot_json TEXT NOT NULL
);
`

// One-shot migration from the immediately preceding schema version (v20 -> v21).
const migrateV20ToV21 = `
ALTER TABLE notification_logs ADD COLUMN target TEXT NOT NULL DEFAULT '';
ALTER TABLE notification_logs ADD COLUMN attempts INTEGER NOT NULL DEFAULT 0;
ALTER TABLE notification_logs ADD COLUMN next_retry_at INTEGER NOT NULL DEFAULT 0;
UPDATE notification_logs SET target = COALESCE(payload ->> 'target', '') WHERE json_valid(payload);
DROP INDEX IF EXISTS idx_notifications_pending;
CREATE INDEX IF NOT EXISTS idx_notifications_pending ON notification_logs(next_retry_at, id) WHERE status = 'pending';

CREATE TABLE IF NOT EXISTS notification_receipts (
	log_id INTEGER NOT NULL REFERENCES notification_logs(id) ON DELETE CASCADE,
	batch_id TEXT NOT NULL,
	job_id TEXT NOT NULL,
	attempt INTEGER NOT NULL,
	execution_id TEXT NOT NULL,
	status TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_notification_receipts_lookup
	ON notification_receipts(batch_id, job_id, attempt, execution_id, status);

INSERT INTO notification_receipts (log_id, batch_id, job_id, attempt, execution_id, status)
SELECT l.id, l.batch_id, item.value ->> 'id', CAST(item.value ->> 'attempt' AS INTEGER),
	COALESCE(item.value ->> 'execution_id', ''), item.value ->> 'status'
FROM notification_logs l CROSS JOIN json_each(l.payload, '$.jobs') item
WHERE l.event_type IN ('job_done', 'failure_batch', 'batch_summary') AND json_valid(l.payload);

DELETE FROM settings WHERE key = 'ui';
`
