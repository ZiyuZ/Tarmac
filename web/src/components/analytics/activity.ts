import type { Job, Node } from '../../types';

const staleSeconds = 15; // Three missed node updates.
const quietSeconds = 120;
const recentReportSeconds = 60;

function age(now: number | undefined, timestamp?: number) {
  return now !== undefined && timestamp ? Math.max(0, now - timestamp) : undefined;
}

export function jobActivity(job: Job, node: Node | undefined, connected: boolean, now: number | undefined) {
  const heartbeat = age(now, node?.last_seen_at);
  const sample = job.execution_id ? node?.execution_activity?.[job.execution_id] : undefined;
  const sampled = age(now, sample?.sampled_at);
  const cpu = age(now, sample?.cpu_at);
  const log = age(now, sample?.log_at);
  const report = age(now, Math.max(sample?.report_at ?? 0, job.progress?.updated_at ?? 0));
  const complete = job.progress?.total != null && job.progress.current === job.progress.total;
  const progress = job.progress?.current == null ? undefined : age(now, job.progress.advanced_at);
  const interval = job.progress?.interval_sec;
  // Allow three normal reporting intervals. Never warn based on job age alone.
  const warnAfter = Math.min(3600, Math.max(300, 3 * (interval ?? 0)));
  const blocked = age(now, sample?.blocked_since);
  const elapsed = age(now, job.started_at);
  const gpuAge = age(now, node?.gpu_sampled_at);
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
    if (now === undefined) return 'unknown';
    if (heartbeat === undefined || heartbeat >= staleSeconds) return 'stale';
    if (sampled !== undefined && sampled >= staleSeconds) return 'staleSample';
    if (sample?.stopped) return 'stopped';
    if (blocked !== undefined && blocked >= 30) return 'blocked';
    if (!complete && progress !== undefined && progress >= warnAfter) return 'unchanged';
    // Prefer the job's own report to incidental CPU/log samples between updates.
    if (report !== undefined && report < recentReportSeconds) return 'report';
    if (latest < staleSeconds) {
      if (log === latest) return 'log';
      return 'cpu';
    }
    if (sampled === undefined) return 'unknown';
    if ((complete || progress === undefined) && quietFor !== undefined && quietFor >= quietSeconds) return 'quiet';
    return 'idle';
  }
  return {
    state: signal(),
    stageEta: !complete && progress !== undefined && progress < warnAfter && connected &&
      node?.status === 'online' && heartbeat !== undefined && heartbeat < staleSeconds
      ? job.progress?.stage_eta_sec : undefined,
    heartbeat,
    cpu,
    log,
    report,
    olderReport: report !== undefined && report >= recentReportSeconds ? report : undefined,
    progress,
    interval,
    warnAfter,
    blocked,
    quietFor,
    sampled,
    gpu,
    processSampled: sample?.process_sampled,
  } as const;
}
