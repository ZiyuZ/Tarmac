import { useEffect, useMemo, useState } from 'react';
import { mergeMetricSteps } from '../components/analytics/curves';
import { LogBuffer, type LogLine } from '../logViewer';
import { api } from '../api';
import type { Job, JobMetric, WorkerLogsResponse } from '../types';
import { isTerminalStatus } from '../utils';

/** Keep the byte cursor when switching tabs or fetching the final page on exit. */
export function useJobLogs(job: Job, enabled: boolean) {
  const buffer = useMemo(() => new LogBuffer(), [job.id, job.execution_id]);
  const [logLines, setLogLines] = useState<LogLine[]>([]);
  const [logError, setLogError] = useState('');
  const terminal = isTerminalStatus(job.status);

  useEffect(() => {
    setLogLines(buffer.snapshot());
    setLogError('');
  }, [buffer]);

  useEffect(() => {
    if (!enabled || !job.execution_id || !job.assigned_node) return;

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
          if (buffer.append(page)) setLogLines(buffer.snapshot());
        } catch {
          reconnect();
        }
      });
      stream.addEventListener('eof', reconnect);
      stream.onerror = reconnect;
    }

    async function catchUp() {
      // Drain history over HTTP before switching to the paced live stream.
      // Publish batches rather than re-rendering the full index for each page.
      let lastPublish = performance.now();
      try {
        while (!cancelled) {
          const page = await api.getJobLogs(job.id, buffer.offset);
          if (cancelled) return;
          const advanced = buffer.append(page);
          if (page.eof || !advanced) {
            setLogLines(buffer.snapshot());
            setLogError('');
            if (!terminal) {
              if (page.eof) reconnect();
              else follow();
            }
            return;
          }
          if (performance.now() - lastPublish > 150) {
            setLogLines(buffer.snapshot());
            lastPublish = performance.now();
          }
        }
      } catch (err) {
        if (cancelled) return;
        setLogLines(buffer.snapshot());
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
  }, [enabled, buffer, job.id, job.execution_id, job.assigned_node, terminal]);

  return { logLines, logError };
}

/** Loads job metrics (polling while the job is active) and derives curve/summary/message views. */
export function useJobMetrics(job: Job) {
  const [metrics, setMetrics] = useState<JobMetric[]>([]);
  useEffect(() => setMetrics([]), [job.id, job.execution_id]);

  useEffect(() => {
    let cancelled = false;
    let timer: number | undefined;
    let after = 0;
    async function loadMetrics() {
      try {
        const data = await api.getJobMetrics(job.id, after, true);
        if (!cancelled && (after === 0 || data.length)) {
          const cursor = after;
          const incoming = cursor ? data.filter((row) => row.id > cursor) : data;
          if (!cursor) setMetrics(incoming);
          else if (incoming.length) {
            setMetrics((prev) => {
              // A worker replay can replace pre-upgrade, untagged history.
              if (incoming[0].execution_id !== prev[0]?.execution_id) return incoming;
              return prev.concat(incoming);
            });
          }
          after = incoming.at(-1)?.id ?? cursor;
        }
      } catch {
        // Keep the last successful sample while the controller is unavailable.
      }
      if (!cancelled && !isTerminalStatus(job.status)) {
        timer = window.setTimeout(loadMetrics, 2500);
      }
    }
    loadMetrics();
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [job.id, job.execution_id, job.status]);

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
        if (m.metrics && Object.keys(m.metrics).length > 0) curve.push(m);
      }
    }
    return {
      curveMetrics: mergeMetricSteps(curve),
      testSummaryEntries: Array.from(summaryMap.entries()),
    };
  }, [metrics]);

  return { metrics, curveMetrics, testSummaryEntries, messageEntries };
}
