import { useArchive } from './useArchive';
import { useMemo, useState } from 'react';
import { canCancelJob, isTerminalStatus } from '../utils';
import { queueOrder, targetNode } from '../components/analytics/queue';
import type { ArchiveEntry, Batch, Job, JobStatus } from '../types';

const emptyJobs: Job[] = [];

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

function countJobs(jobs: ArchiveEntry[] = []) {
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

  const archiveRevision = useMemo(() => JSON.stringify(batches.filter(b => b.archived)
    .map(b => [b.id, b.archived_at, b.updated_at, b.purge_pending, b.project_dir])), [batches]);
  const params = new URLSearchParams({ q: query });
  if (query) {
    for (const key of statuses) {
      if (labels[key].toLowerCase().includes(query)) params.append('label', key);
    }
  }
  const archiveQuery = params.toString();
  const archive = useArchive('counts', tab === 'archived', archiveQuery, archiveRevision);
  const summaries = useMemo(() => {
    const groups = new Map<string, { name: string; count: number; matches: ReturnType<typeof countJobs> }>();
    for (const row of archive.rows) {
      const group = groups.get(row.batch_id) ?? { name: row.name, count: 0, matches: countJobs() };
      group.count += row.total;
      group.matches[row.status] += row.matched;
      group.matches.all += row.matched;
      groups.set(row.batch_id, group);
    }
    return groups;
  }, [archive.rows]);

  const active = tab === 'active' ? jobs : emptyJobs;
  const { positions, firstByBatch, jobsByBatch, batchRank } = useMemo(
    () => queueOrder(active, batches),
    [active, batches],
  );

  // The global archive action always considers all jobs, including hidden rows.
  const completedIds = useMemo(() => batches.filter((batch) => {
    const group = jobsByBatch.get(batch.id);
    return !batch.archived && group?.length && group.every((job) => isTerminalStatus(job.status));
  }).map((batch) => batch.id), [batches, jobsByBatch]);

  // Totals precede status filtering. Archived rows are only fetched on expand.
  const { totals, filteredBatches } = useMemo(() => {
    const totals = countJobs();
    const filteredBatches = batches
      .filter(b => Boolean(b.archived) === (tab === 'archived'))
      .sort((a, b) => batchRank(a.id) - batchRank(b.id) || b.created_at - a.created_at)
      .flatMap(batch => {
        const group = jobsByBatch.get(batch.id) ?? [];
        const batchMatches = !query || [batch.id, batch.project_dir].some(s => s?.toLowerCase().includes(query));
        const matched = batchMatches ? group : group.filter(j =>
          [j.name, j.id, j.status, labels[j.status], j.command.join(' '), j.assigned_node, targetNode(j), j.failure_reason]
            .some(s => s?.toLowerCase().includes(query)));
        const summary = batch.archived ? summaries.get(batch.id) : undefined;
        const matches = summary?.matches ?? countJobs(matched);
        totals.all += matches.all;
        for (const key of statuses) totals[key] += matches[key];
        if (!matches[status] && !(batchMatches && status === 'all')) return [];
        const counts = status === 'all' ? matches : { ...countJobs(), all: matches[status], [status]: matches[status] };
        const visibleJobs = status === 'all' ? matched : matched.filter(j => j.status === status);
        const busy = group.some(j => !isTerminalStatus(j.status));
        const hasJobs = (summary?.count ?? group.length) > 0;
        const cancellable = group.filter(j => canCancelJob(j.status)).length;
        const runningOrCollecting = group.filter(j => j.status === 'running' || j.status === 'collecting' ||
          (j.status === 'queued' && !!j.execution_id)).length;
        return [{ batch, visibleJobs, counts, busy, hasJobs, cancellable, runningOrCollecting }];
      });
    return { totals, filteredBatches };
  }, [batches, tab, jobsByBatch, summaries, batchRank, labels, query, status]);

  return {
    archive, archiveQuery, archiveRevision, summaries,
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
