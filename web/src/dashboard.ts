import type { Batch, Job, JobProgressEvent, Node } from './types';
import { isAwaitingDispatch } from './utils.ts';

// Replay events received while fetching a snapshot. Only the most recent
// request may replace a section, even if an earlier one finishes last.
export function liveSnapshot<T>() {
  type Change = (value: T) => T;
  let pending: Change[] | undefined;
  return {
    record(change: Change) {
      pending?.push(change);
      return change;
    },
    async read(request: Promise<T>) {
      const changes: Change[] = [];
      pending = changes;
      try {
        const value = await request;
        if (pending === changes) return changes.reduce<T>((current, apply) => apply(current), value);
      } catch (error) {
        if (pending === changes) throw error;
      } finally {
        if (pending === changes) pending = undefined;
      }
    },
  };
}

export function upsert<T extends Batch | Job | Node>(rows: T[], row: T, append = false) {
  const index = rows.findIndex((item) => item.id === row.id);
  if (index < 0) return append ? [...rows, row] : [row, ...rows];
  const current = rows[index];
  if ('config_revision' in row && 'config_revision' in current && row.config_revision < current.config_revision) {
    return rows;
  }
  const next = [...rows];
  next[index] = row;
  return next;
}

export function applyProgress(jobs: Job[], event: JobProgressEvent) {
  return jobs.map((job) =>
    job.id === event.job_id && job.execution_id === event.execution_id
      ? { ...job, progress: event.progress }
      : job,
  );
}

export function applyPriorities(jobs: Job[], priorities: Record<string, number>) {
  return jobs.map((job) =>
    isAwaitingDispatch(job) && Object.hasOwn(priorities, job.id)
      ? { ...job, priority: priorities[job.id] }
      : job,
  );
}
