import { useCallback, useEffect, useMemo, useState } from 'react';
import { api } from '../api';
import type { Job, JobMetric } from '../types';
import { isTerminalStatus } from '../utils';

/** Streams job logs over SSE while running (falling back to fetch), or loads them once when finished. */
export function useJobLogs(job: Job, enabled: boolean) {
  const [rawLogs, setRawLogs] = useState('');
  const [logError, setLogError] = useState('');

  useEffect(() => {
    if (!enabled) return;
    // Each new stream starts at byte zero.
    setRawLogs('');
    setLogError('');
    if (!job.execution_id || !job.assigned_node) {
      return;
    }

    let cancelled = false;
    let es: EventSource | null = null;

    if (!isTerminalStatus(job.status)) {
      es = new EventSource(`/api/jobs/${encodeURIComponent(job.id)}/logs?follow=1`);
      es.addEventListener('log', (e) => {
        if (cancelled) return;
        try {
          const payload = JSON.parse((e as MessageEvent).data) as { data: string };
          if (payload.data) {
            setRawLogs((prev) => prev + payload.data);
          }
        } catch {
          // ignore
        }
      });
      es.addEventListener('eof', () => {
        es?.close();
      });
      es.onerror = () => {
        es?.close();
        api
          .getJobLogs(job.id, 0)
          .then((res) => {
            if (!cancelled && res.data) setRawLogs(res.data);
          })
          .catch((err) => {
            if (!cancelled) setLogError(err instanceof Error ? err.message : 'Failed to load logs');
          });
      };
    } else {
      api
        .getJobLogs(job.id, 0)
        .then((res) => {
          if (!cancelled) setRawLogs(res.data ?? '');
        })
        .catch((err) => {
          if (!cancelled) setLogError(err instanceof Error ? err.message : 'Failed to load logs');
        });
    }

    return () => {
      cancelled = true;
      es?.close();
    };
  }, [enabled, job.id, job.execution_id, job.assigned_node, job.status]);

  return { rawLogs, logError };
}

/** Loads job metrics (polling while the job is active) and derives curve/summary/message views. */
export function useJobMetrics(job: Job) {
  const [metrics, setMetrics] = useState<JobMetric[]>([]);

  const loadMetrics = useCallback(async () => {
    try {
      const data = await api.getJobMetrics(job.id, 0);
      setMetrics(data);
    } catch {
      // ignore
    }
  }, [job.id]);

  useEffect(() => {
    loadMetrics();
    if (isTerminalStatus(job.status)) return;
    const timer = window.setInterval(loadMetrics, 2500);
    return () => window.clearInterval(timer);
  }, [job.status, loadMetrics]);

  const messageEntries = useMemo(
    () =>
      metrics
        .filter((m): m is JobMetric & { message: string } =>
          Boolean(m.message && m.message.trim() !== ''),
        )
        .sort((a, b) => b.created_at - a.created_at || b.id - a.id),
    [metrics],
  );

  const { curveMetrics, testSummaryEntries } = useMemo(() => {
    const curve: JobMetric[] = [];
    const summaryMap = new Map<string, number>();
    for (const m of metrics) {
      if (m.phase === 'test' || m.phase === 'summary') {
        if (m.metrics) {
          for (const [k, v] of Object.entries(m.metrics)) {
            if (typeof v === 'number' && Number.isFinite(v)) {
              summaryMap.set(k, v);
            }
          }
        }
      } else {
        curve.push(m);
      }
    }
    return {
      curveMetrics: curve,
      testSummaryEntries: Array.from(summaryMap.entries()),
    };
  }, [metrics]);

  return { metrics, curveMetrics, testSummaryEntries, messageEntries };
}
