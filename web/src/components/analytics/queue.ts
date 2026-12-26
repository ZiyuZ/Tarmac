import type { Batch, Job } from '../../types';
import { isAwaitingDispatch, isTerminalStatus } from '../../utils.ts';

export function targetNode(job: Pick<Job, 'node_req'>): string {
  return job.node_req && job.node_req !== 'auto' ? job.node_req : '';
}

// SSE updates replace individual rows in place. Rebuild the controller's global
// order before grouping or filtering, so hidden jobs still own their positions.
// Displayed wait positions count earlier active jobs that can compete for the
// same target node: pinned jobs on different nodes are independent, while auto
// jobs ahead still count as potential competitors.
export function queueOrder(jobs: Job[], batches: readonly Batch[] = []) {
  const pausedBatches = new Set<string>();
  for (const batch of batches) {
    if (batch.paused) pausedBatches.add(batch.id);
  }
  const isPaused = (job: Job) =>
    pausedBatches.has(job.batch_id) ||
    Boolean(job.queue_reasons?.some(({ code }) => code === 'batch_paused'));

  const globalPositions = new Map<string, number>();
  const positions = new Map<string, number>();
  const firstByBatch = new Map<string, number>();
  const pending = jobs.filter((job) => isAwaitingDispatch(job) && !job.restarting);
  pending.sort((a, b) =>
    b.priority - a.priority || a.created_at - b.created_at || (a.id < b.id ? -1 : a.id > b.id ? 1 : 0),
  );

  let activeTotal = 0;
  let activeAuto = 0;
  const activeByNode = new Map<string, number>();

  for (const job of pending) {
    const globalPos = globalPositions.size + 1;
    globalPositions.set(job.id, globalPos);
    if (!firstByBatch.has(job.batch_id)) firstByBatch.set(job.batch_id, globalPos);

    if (isPaused(job)) continue;

    const target = targetNode(job);
    const ahead = target ? activeAuto + (activeByNode.get(target) ?? 0) : activeTotal;
    positions.set(job.id, ahead + 1);

    activeTotal += 1;
    if (target) {
      activeByNode.set(target, (activeByNode.get(target) ?? 0) + 1);
    } else {
      activeAuto += 1;
    }
  }

  // Keep work already in flight visible above pending rows and finished history.
  const jobsByBatch = new Map<string, Job[]>();
  for (const job of jobs) {
    const group = jobsByBatch.get(job.batch_id) ?? [];
    group.push(job);
    jobsByBatch.set(job.batch_id, group);
  }
  const tail = globalPositions.size + 1;
  const rank = (job: Job) => globalPositions.get(job.id) ?? (isTerminalStatus(job.status) ? tail : 0);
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
export function queueWarnings(job: Job, labels: Record<string, string>, details = false): string[] {
  if (job.status !== 'queued' || !job.queue_reasons?.length) return [];
  if (!details && job.queue_reasons.some(({ code }) => temporary.has(code))) return [];
  const shownNode = job.assigned_node || targetNode(job);
  return job.queue_reasons.flatMap(({ code, node, detail }) => {
    if (!Object.hasOwn(labels, code)) return [];
    const candidate = node !== shownNode ? node : undefined;
    const context = code === 'no_node' && detail === 'auto' ? undefined : detail;
    return [[labels[code], candidate, context].filter(Boolean).join(' · ')];
  });
}
