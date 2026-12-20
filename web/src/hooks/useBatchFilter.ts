import { useMemo, useState } from 'react';
import { canCancelJob, isTerminalStatus } from '../utils';
import { queueOrder, targetNode } from '../components/analytics/queue';
import type { Batch, Job, JobStatus } from '../types';

export const statuses = [
  'running',
  'syncing',
  'collecting',
  'queued',
  'failed',
  'blocked',
  'succeeded',
  'cancelled',
] as const satisfies readonly JobStatus[];

export type StatusFilter = JobStatus | 'all';

function countJobs(jobs: Job[]) {
  const counts: Record<StatusFilter, number> = {
    all: jobs.length,
    running: 0,
    syncing: 0,
    collecting: 0,
    queued: 0,
    failed: 0,
    blocked: 0,
    succeeded: 0,
    cancelled: 0,
  };
  for (const job of jobs) counts[job.status]++;
  return counts;
}

export function useBatchFilter(batches: Batch[], jobs: Job[], labels: Record<JobStatus, string>) {
  const [tab, setTab] = useState<'active' | 'archived'>('active');
  const [search, setSearch] = useState('');
  const [status, setStatus] = useState<StatusFilter>('all');
  const query = search.trim().toLowerCase();

  const { positions, firstByBatch, jobsByBatch, batchRank } = useMemo(
    () => queueOrder(jobs, batches),
    [jobs, batches],
  );

  // The global archive action always considers all jobs, including hidden rows.
  const completedIds = useMemo(() => batches.filter((batch) => {
    const group = jobsByBatch.get(batch.id);
    return !batch.archived && group?.length && group.every((job) => isTerminalStatus(job.status));
  }).map((batch) => batch.id), [batches, jobsByBatch]);

  // Counts reflect the current tab and text query, before narrowing by status.
  const matches = useMemo(
    () =>
      batches
        .filter((b) => Boolean(b.archived) === (tab === 'archived'))
        .sort((a, b) => batchRank(a.id) - batchRank(b.id) || b.created_at - a.created_at)
        .map((batch) => {
          const allJobs = jobsByBatch.get(batch.id) ?? [];
          const batchMatches =
            !query || [batch.id, batch.project_dir].some((s) => s?.toLowerCase().includes(query));
          const matched = batchMatches
            ? allJobs
            : allJobs.filter((j) =>
                [
                  j.name,
                  j.id,
                  j.command.join(' '),
                  j.assigned_node,
                  targetNode(j),
                  j.status,
                  labels[j.status],
                  j.failure_reason,
                ].some((s) => s?.toLowerCase().includes(query)),
              );
          return { batch, matched, batchMatches, allJobs };
        }),
    [batches, tab, jobsByBatch, batchRank, labels, query],
  );

  const totals = useMemo(() => countJobs(matches.flatMap((m) => m.matched)), [matches]);
  const filteredBatches = useMemo(
    () =>
      matches.flatMap(({ batch, matched, allJobs, batchMatches }) => {
        const visibleJobs = status === 'all' ? matched : matched.filter((j) => j.status === status);
        if (!visibleJobs.length && !(batchMatches && status === 'all')) return [];
        const counts = countJobs(visibleJobs);
        const busy = allJobs.some((j) => !isTerminalStatus(j.status));
        const hasJobs = allJobs.length > 0;
        const cancellable = allJobs.filter((j) => canCancelJob(j.status)).length;
        const runningOrCollecting = allJobs.filter(
          (j) => j.status === 'running' || j.status === 'collecting' || (j.status === 'queued' && !!j.execution_id),
        ).length;
        return [{ batch, visibleJobs, counts, busy, hasJobs, cancellable, runningOrCollecting }];
      }),
    [matches, status],
  );

  return {
    tab,
    setTab,
    search,
    setSearch,
    status,
    setStatus,
    totals,
    filteredBatches,
    positions,
    firstByBatch,
    completedIds,
    filtering: Boolean(query) || status !== 'all',
    reset: () => {
      setSearch('');
      setStatus('all');
    },
  };
}
