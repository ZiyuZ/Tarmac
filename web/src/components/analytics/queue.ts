import type { Batch, Job } from '../../types';
import { isTerminalStatus } from '../../utils.ts';

// SSE updates replace individual rows in place. Rebuild the controller's global
// order before grouping or filtering, so hidden jobs still own their positions.
export function queueOrder(jobs: Job[]) {
  const positions = new Map<string, number>();
  const firstByBatch = new Map<string, number>();
  const pending = jobs.filter((job) => job.status === 'queued' && !job.execution_id);
  pending.sort((a, b) =>
    b.priority - a.priority || a.created_at - b.created_at || (a.id < b.id ? -1 : a.id > b.id ? 1 : 0),
  );
  for (const job of pending) {
    const position = positions.size + 1;
    positions.set(job.id, position);
    if (!firstByBatch.has(job.batch_id)) firstByBatch.set(job.batch_id, position);
  }

  // Keep work already in flight visible above pending rows and finished history.
  const jobsByBatch = new Map<string, Job[]>();
  for (const job of jobs) {
    const group = jobsByBatch.get(job.batch_id) ?? [];
    group.push(job);
    jobsByBatch.set(job.batch_id, group);
  }
  const tail = positions.size + 1;
  const rank = (job: Job) => positions.get(job.id) ?? (isTerminalStatus(job.status) ? tail : 0);
  for (const group of jobsByBatch.values()) group.sort((a, b) => rank(a) - rank(b));
  const batchRank = (id: string) => {
    const firstJob = jobsByBatch.get(id)?.[0];
    return firstJob ? rank(firstJob) : tail;
  };
  return { positions, firstByBatch, jobsByBatch, batchRank };
}

// Use the entire batch and queue, even when the current filter hides some jobs.
export function batchQueueActions(batch: Batch, busy: boolean, firstByBatch: ReadonlyMap<string, number>) {
  const active = !batch.archived && !batch.purge_pending;
  return {
    canAppend: active,
    canSchedule: active && (busy || !!batch.paused),
    canMove: active && firstByBatch.size > 1 && firstByBatch.has(batch.id),
    canArchive: active && !busy,
  };
}

const temporary = new Set(['batch_paused', 'workspace', 'dependency', 'worker', 'gpu_busy', 'external', 'vram']);

// A viable candidate can wait for resources even if other nodes are offline.
export function queueWarnings(job: Job, labels: Record<string, string>): string[] {
  if (job.status !== 'queued' || !job.queue_reasons?.length) return [];
  if (job.queue_reasons.some(({ code }) => temporary.has(code))) return [];
  return job.queue_reasons.flatMap(({ code, node, detail }) => {
    if (!Object.hasOwn(labels, code)) return [];
    const candidate = node !== job.assigned_node ? node : undefined;
    const context = code === 'no_node' && detail === 'auto' ? undefined : detail;
    return [[labels[code], candidate, context].filter(Boolean).join(' · ')];
  });
}
