import { useEffect, useLayoutEffect, useMemo, useState } from 'react';
import { finalPhase } from '../components/analytics/metrics';
import { mergeMetricSteps } from '../components/analytics/curves';
import { emptyLogs, LogBuffer, type LogSnapshot } from '../logViewer';
import { api } from '../api';
import type { Job, JobMetric, ReportMetadata, WorkerLogsResponse } from '../types';
import { isTerminalStatus } from '../utils';

/** Keep the byte cursor when switching tabs or fetching the final page on exit. */
export function useJobLogs(job: Job, enabled: boolean, attempt?: number) {
  const buffer = useMemo(() => new LogBuffer(), [job.id, job.execution_id, attempt]);
  const [logs, setLogs] = useState<LogSnapshot | null>(null);
  const [logError, setLogError] = useState('');
  const terminal = !!attempt || isTerminalStatus(job.status);
  const readable = !!attempt || (!!job.execution_id && !!job.assigned_node);

  useLayoutEffect(() => {
    setLogs(null);
    setLogError('');
  }, [buffer]);

  useEffect(() => {
    if (!enabled || !readable) return;

    let cancelled = false;
    let stream: EventSource | null = null;
    let timer: number | undefined;

    function reconnect() {
      stream?.close();
      stream = null;
      window.clearTimeout(timer);
      if (!cancelled) timer = window.setTimeout(catchUp, 1500);
    }

    function follow() {
      stream = new EventSource(
        `/api/jobs/${encodeURIComponent(job.id)}/logs?follow=1&offset=${buffer.offset}`,
      );
      stream.addEventListener('log', (event) => {
        if (cancelled || event.target !== stream) return;
        try {
          const page: WorkerLogsResponse = JSON.parse((event as MessageEvent).data);
          if (buffer.append(page)) setLogs(buffer.snapshot());
        } catch {
          reconnect();
        }
      });
      stream.addEventListener('eof', reconnect);
      stream.onerror = reconnect;
    }

    async function catchUp() {
      // Load the recent tail first so huge logs don't exhaust browser memory,
      // then drain any remaining bytes before switching to the live stream.
      let lastPublish = -Infinity;
      try {
        while (!cancelled) {
          const initialTail = buffer.offset === 0 ? 2000 : undefined;
          const page = await api.getJobLogs(job.id, buffer.offset, attempt, initialTail);
          if (cancelled) return;
          const advanced = buffer.append(page);
          if (page.eof || !advanced) {
            setLogs(buffer.snapshot());
            setLogError('');
            if (!terminal) {
              if (page.eof) reconnect();
              else follow();
            }
            return;
          }
          if (performance.now() - lastPublish > 150) {
            setLogs(buffer.snapshot());
            lastPublish = performance.now();
          }
        }
      } catch (err) {
        if (cancelled) return;
        setLogs(buffer.snapshot());
        setLogError(err instanceof Error ? err.message : String(err));
        if (!terminal) reconnect();
      }
    }

    catchUp();
    return () => {
      cancelled = true;
      stream?.close();
      window.clearTimeout(timer);
    };
  }, [enabled, buffer, job.id, readable, attempt, terminal]);

  const logsLoading = logs === null && readable;
  return { logs: logs ?? emptyLogs, logError, logsLoading };
}

/** Loads job metrics (polling while the job is active) and derives curve/summary/message views. */
export function useJobMetrics(job: Job, attempt?: number) {
  const [metrics, setMetrics] = useState<JobMetric[]>([]);
  const [metricsLoading, setMetricsLoading] = useState(true);
  const [metricsError, setMetricsError] = useState('');
  const viewingPrevious = attempt !== undefined && attempt !== job.attempt;
  useEffect(() => {
    setMetrics([]);
    setMetricsLoading(true);
    setMetricsError('');
  }, [job.id, job.execution_id, attempt]);

  useEffect(() => {
    let cancelled = false;
    let timer: number | undefined;
    let after = 0;
    async function loadMetrics() {
      try {
        const data = await api.getJobMetrics(job.id, after, true, attempt ?? 'current');
        if (!cancelled && (after === 0 || data.length)) {
          const cursor = after;
          const incoming = cursor ? data.filter((row) => row.id > cursor) : data;
          if (!cursor) setMetrics(incoming);
          else if (incoming.length) setMetrics((prev) => prev.concat(incoming));
          after = incoming.at(-1)?.id ?? cursor;
        }
        if (!cancelled) setMetricsError('');
      } catch (err) {
        if (!cancelled) setMetricsError(err instanceof Error ? err.message : String(err));
      } finally {
        if (!cancelled) setMetricsLoading(false);
      }
      if (!cancelled && !viewingPrevious && !isTerminalStatus(job.status)) {
        timer = window.setTimeout(loadMetrics, 2500);
      }
    }
    loadMetrics();
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [job.id, job.execution_id, job.status, attempt, viewingPrevious]);

  const messageEntries = useMemo(
    () =>
      metrics
        .filter((m): m is JobMetric & { message: string } =>
          Boolean(m.message && m.message.trim() !== ''),
        )
        .sort((a, b) => b.created_at - a.created_at || b.id - a.id),
    [metrics],
  );

  const { curveMetrics, summaries, metadata } = useMemo(() => {
    const metadata: ReportMetadata = {};
    const curve: JobMetric[] = [];
    const finals = { test: new Map<string, number>(), summary: new Map<string, number>() };
    for (const row of metrics) {
      if (row.config) metadata.config = row.config;
      if (row.conclusion) metadata.conclusion = row.conclusion;
      if (!row.metrics || !Object.keys(row.metrics).some((key) => key !== 'epoch')) continue;
      const phase = row.phase;
      if (finalPhase(phase)) {
        for (const [key, value] of Object.entries(row.metrics)) {
          if (key !== 'epoch' && Number.isFinite(value)) finals[phase].set(key, value);
        }
      } else {
        curve.push(row);
      }
    }
    return {
      metadata,
      curveMetrics: mergeMetricSteps(curve),
      summaries: (['test', 'summary'] as const)
        .filter((phase) => finals[phase].size)
        .map((phase) => ({ phase, entries: [...finals[phase]] })),
    };
  }, [metrics]);

  return { metadata, curveMetrics, summaries, messageEntries, metricsLoading, metricsError };
}
