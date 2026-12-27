import { useCallback, useEffect, useMemo, useState } from 'react';
import { api } from '../api';
import { applyPriorities, applyProgress, liveSnapshot, upsert } from '../dashboard';
import { useI18n } from '../i18n';
import type { Batch, Job, Node, Notifier } from '../types';
import { useGlobalSSE } from './useSSE';
import { useSystemSettings } from './useSystemSettings';

function useSection<T>(initial: T, request: () => Promise<T>) {
  const { t } = useI18n();
  const [snapshot] = useState(liveSnapshot<T>);
  const [data, setData] = useState(initial);
  const [ready, setReady] = useState(false);
  const [error, setError] = useState<string>();
  const refresh = useCallback(async () => {
    try {
      const next = await snapshot.read(request());
      if (next === undefined) return;
      setData(next);
      setError(undefined);
      setReady(true);
    } catch (err) {
      setError(err instanceof Error ? err.message : t.app.connectError);
    }
  }, [request, snapshot, t.app.connectError]);
  const update = (change: (data: T) => T) => setData(snapshot.record(change));
  return { data, ready, error, refresh, update };
}

async function listQueue() {
  const [batches, jobs] = await Promise.all([api.listBatches(), api.listJobs({ archived: false })]);
  return { batches, jobs };
}

export function useDashboard(selectedJobId: string | null, clearSelection: () => void) {
  const { receive, setConnected, reload } = useSystemSettings();
  const queue = useSection<{ batches: Batch[]; jobs: Job[] }>({ batches: [], jobs: [] }, listQueue);
  const nodes = useSection<Node[]>([], api.listNodes);
  const notifiers = useSection<Notifier[]>([], api.listNotifiers);
  const version = useSection({ version: '' }, api.getVersion);
  const { batches, jobs } = queue.data;
  const refreshQueue = queue.refresh;
  const refreshNodes = nodes.refresh;
  const refreshNotifiers = notifiers.refresh;
  const refreshVersion = version.refresh;
  const refreshAll = useCallback(async () => {
    await Promise.all([refreshQueue(), refreshNodes(), refreshNotifiers(), refreshVersion()]);
  }, [refreshQueue, refreshNodes, refreshNotifiers, refreshVersion]);

  // A newly submitted job can arrive without a batch event. Coalesce
  // missing-batch lookups across all rows in the same render.
  const batchIds = useMemo(() => new Set(batches.map((batch) => batch.id)), [batches]);
  const missingBatch = useMemo(
    () => jobs.find((job) => !batchIds.has(job.batch_id))?.batch_id,
    [batchIds, jobs],
  );
  useEffect(() => {
    if (queue.ready && missingBatch) void refreshQueue();
  }, [missingBatch, queue.ready, refreshQueue]);

  const handleJobUpdated = (job: Job) => queue.update((q) => ({ ...q, jobs: upsert(q.jobs, job) }));
  const { connected } = useGlobalSSE({
    onSettingsUpdated: receive,
    onNotifiersChanged: refreshNotifiers,
    onNodeDeleted: (id) => nodes.update((rows) => rows.filter((n) => n.id !== id)),
    onNodeUpdated: (node) => nodes.update((rows) => upsert(rows, node, true)),
    onBatchUpdated: (batch) => {
      queue.update((q) => ({
        batches: upsert(q.batches, batch),
        jobs: batch.archived ? q.jobs.filter(j => j.batch_id !== batch.id) : q.jobs,
      }));
      // Restoring a batch brings back terminal siblings that emit no job event.
      if (!batch.archived && batches.some(b => b.id === batch.id && b.archived)) void refreshQueue();
    },
    onBatchDeleted: (id) => {
      queue.update((q) => ({
        batches: q.batches.filter((batch) => batch.id !== id),
        jobs: q.jobs.filter((job) => job.batch_id !== id),
      }));
      if (jobs.some((job) => job.id === selectedJobId && job.batch_id === id)) clearSelection();
    },
    onBatchesArchived: (ids) => {
      const archived = new Set(ids);
      queue.update((q) => ({
        jobs: q.jobs.filter(j => !archived.has(j.batch_id)),
        batches: q.batches.map((b) => archived.has(b.id) ? { ...b, archived: true } : b),
      }));
    },
    onQueueReordered: (priorities) => queue.update((q) => ({ ...q, jobs: applyPriorities(q.jobs, priorities) })),
    onJobUpdated: handleJobUpdated,
    onJobProgress: (event) => queue.update((q) => ({ ...q, jobs: applyProgress(q.jobs, event) })),
    onSubscribed: refreshAll,
    onResync: () => { void refreshAll(); void reload(); },
  });
  // Subscribe before reading. A proxy blocking SSE must not block HTTP views.
  useEffect(() => {
    if (connected || queue.ready) return;
    const timer = window.setTimeout(() => { void refreshAll(); void reload(); }, 800);
    return () => window.clearTimeout(timer);
  }, [connected, queue.ready, refreshAll, reload]);
  useEffect(() => setConnected(connected), [connected, setConnected]);

  return {
    batches, jobs, nodes: nodes.data, notifiers: notifiers.data, version: version.data.version,
    connected, refreshAll, refreshQueue, refreshNodes, refreshNotifiers, handleJobUpdated,
    ready: { batches: queue.ready, nodes: nodes.ready, notifiers: notifiers.ready, settings: true },
    failures: { batches: queue.error, nodes: nodes.error, notifiers: notifiers.error, settings: undefined },
  };
}
