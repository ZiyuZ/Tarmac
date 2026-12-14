import type { EnvPair, Job, JobConfig, JobPatch } from './types';

export function canEditJob(job: Job) {
  return job.status === 'failed' || (job.status === 'queued' && !job.execution_id && !job.assigned_node);
}

export function editConflict(original: Job, live: Job) {
  return !canEditJob(live) || original.status !== live.status || original.config_revision !== live.config_revision || original.attempt !== live.attempt;
}

// The worker treats one string as a shell script. New jobs created in the UI
// may also carry the explicit bash wrapper. Keep that wrapper intact on edit.
export function scriptIndex(command: string[]) {
  if (command.length === 1) return 0;
  if (command.length === 3 && command[0] === 'bash' && command[1] === '-lc') return 2;
  return -1;
}

export function formatCommand(command: string[]) {
  if (command.length === 1) return command[0];
  return command.map(arg => /^[A-Za-z0-9_./:@+-]+$/.test(arg) ? arg : "'" + arg.replaceAll("'", "'\\''") + "'").join(' ');
}

export function environmentValid(pairs: EnvPair[]) {
  const seen = new Set<string>();
  for (const { key, value } of pairs) {
    if (!key.trim() || /[=\0]/.test(key) || value.includes('\0') || seen.has(key)) return false;
    seen.add(key);
  }
  return true;
}

export function jobPatch(job: Job, config: JobConfig): JobPatch | undefined {
  const patch: Partial<JobConfig> = {};
  if (JSON.stringify(config.command) !== JSON.stringify(job.command)) patch.command = config.command;
  if (JSON.stringify(config.require_tags) !== JSON.stringify(job.require_tags ?? [])) patch.require_tags = config.require_tags;
  if (config.node !== (job.node_req || 'auto')) patch.node = config.node;
  for (const key of ['gpus', 'min_vram_mb', 'min_disk_gb', 'max_retries'] as const) {
    if (config[key] !== job[key]) patch[key] = config[key];
  }
  const prev = job.env ?? {};
  if (Object.keys(prev).length !== Object.keys(config.env).length ||
      Object.entries(config.env).some(([name, value]) => prev[name] !== value)) {
    patch.env = config.env;
  }
  if (!Object.keys(patch).length) return;
  return { expected_status: job.status, expected_revision: job.config_revision, expected_attempt: job.attempt, ...patch };
}
