import type { EnvPair, Job, JobConfig, JobPatch } from './types';

export function canEditJob(job: Job) {
  return job.status === 'failed' || (job.status === 'queued' && !job.execution_id && !job.assigned_node && !job.restarting && !job.requeuing);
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

// A copy keeps the inputs and dependency IDs, but never carries secrets or
// opts a new job into resetting a remote workspace.
export function jobFields(source?: Job, editing = false) {
  return {
    nodeReq: source?.node_req || 'auto',
    gpus: source?.gpus ?? 0,
    minVramMb: source?.min_vram_mb ?? 0,
    minDiskGb: source?.min_disk_gb ?? 0,
    requireTagsText: source?.require_tags?.join(', ') ?? '',
    workDir: source?.work_dir ?? '',
    cleanWorkspace: editing && !!source?.clean_workspace,
    injectPython: !!source?.inject_python,
    collectGlob: source?.collect_glob ?? '',
    dependsOnText: source?.depends_on?.join(', ') ?? '',
    envPairs: Object.entries(editing ? source?.env ?? {} : {}).map(([key, value]) => ({ key, value })),
  };
}

function parseList(text: string, original?: string[]) {
  if (original?.join(', ') === text) return original;
  return text.split(',').map(value => value.trim()).filter(Boolean);
}

export function jobOptions(fields: ReturnType<typeof jobFields>, source?: Job) {
  return {
    work_dir: fields.workDir === source?.work_dir ? source.work_dir : fields.workDir.trim(),
    clean_workspace: fields.cleanWorkspace,
    inject_python: fields.injectPython,
    collect_glob: fields.collectGlob === source?.collect_glob ? source.collect_glob : fields.collectGlob.trim(),
    depends_on: parseList(fields.dependsOnText, source?.depends_on),
    node: fields.nodeReq,
    gpus: fields.gpus,
    min_vram_mb: fields.minVramMb,
    min_disk_gb: fields.minDiskGb,
    require_tags: parseList(fields.requireTagsText, source?.require_tags),
    env: Object.fromEntries(fields.envPairs.map(({ key, value }) => [key, value])),
  };
}

// Creation can inherit a batch directory. An explicit empty work_dir is
// meaningful on edit, so only apply this omission to new jobs.
export function jobCreateOptions({ work_dir, ...options }: ReturnType<typeof jobOptions>) {
  return work_dir ? { ...options, work_dir, project_dir: work_dir } : options;
}

export function jobPatch(job: Job, config: JobConfig): JobPatch | undefined {
  const patch: Partial<JobConfig> = {};
  if (JSON.stringify(config.command) !== JSON.stringify(job.command)) patch.command = config.command;
  if (JSON.stringify(config.require_tags) !== JSON.stringify(job.require_tags ?? [])) patch.require_tags = config.require_tags;
  if (config.depends_on && JSON.stringify(config.depends_on) !== JSON.stringify(job.depends_on ?? [])) {
    patch.depends_on = config.depends_on;
  }
  for (const key of ['clean_workspace', 'inject_python'] as const) {
    if (config[key] !== undefined && config[key] !== !!job[key]) patch[key] = config[key];
  }
  for (const key of ['work_dir', 'collect_glob'] as const) {
    if (config[key] !== undefined && config[key] !== (job[key] ?? '')) patch[key] = config[key];
  }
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
