import type { Job, Node } from '../../types';

const staleSeconds = 15; // Three missed node updates.
const quietSeconds = 120;

function age(now: number, timestamp?: number) {
  return timestamp ? Math.max(0, now - timestamp) : undefined;
}

export function jobActivity(job: Job, node: Node | undefined, connected: boolean, now: number) {
  const heartbeat = age(now, node?.last_seen_at);
  // Worker and controller clocks may differ, especially on a resumed VM.
  const workerNow = node?.worker_time ? node.worker_time + (heartbeat ?? 0) : now;
  const sample = job.execution_id ? node?.execution_activity?.[job.execution_id] : undefined;
  const sampled = age(workerNow, sample?.sampled_at);
  const cpu = age(workerNow, sample?.cpu_at);
  const log = age(workerNow, sample?.log_at);
  const report = age(workerNow, Math.max(sample?.report_at ?? 0, job.progress?.updated_at ?? 0));
  const blocked = age(workerNow, sample?.blocked_since);
  const elapsed = age(workerNow, job.started_at);
  const gpuAge = age(workerNow, node?.gpu_sampled_at);
  const cards = node?.gpu_snapshot?.filter((g) => g.assigned_job_id === job.id) ?? [];
  const gpu =
    connected &&
    node?.status === 'online' &&
    heartbeat !== undefined &&
    heartbeat < staleSeconds &&
    !node.gpu_probe_error &&
    gpuAge !== undefined &&
    gpuAge < staleSeconds &&
    cards.length
      ? Math.round(cards.reduce((sum, g) => sum + g.utilization, 0) / cards.length)
      : undefined;

  const latest = Math.min(cpu ?? Infinity, log ?? Infinity, report ?? Infinity);
  const quietFor = Number.isFinite(latest) ? latest : elapsed;
  function signal() {
    if (!connected) return 'disconnected';
    if (!node || node.status !== 'online') return 'offline';
    if (heartbeat === undefined || heartbeat >= staleSeconds) return 'stale';
    if (sampled !== undefined && sampled >= staleSeconds) return 'staleSample';
    if (sample?.stopped) return 'stopped';
    if (blocked !== undefined && blocked >= 30) return 'blocked';
    if (latest < staleSeconds) {
      if (report === latest) return 'report';
      if (log === latest) return 'log';
      return 'cpu';
    }
    if (sampled === undefined) return 'unknown';
    if (quietFor !== undefined && quietFor >= quietSeconds) return 'quiet';
    return 'idle';
  }
  return {
    state: signal(),
    heartbeat,
    cpu,
    log,
    report,
    blocked,
    quietFor,
    sampled,
    gpu,
    processSampled: sample?.process_sampled,
  } as const;
}
