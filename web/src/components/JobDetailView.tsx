import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertTriangle,
  ArrowDown,
  Check,
  ChevronDown,
  ChevronRight,
  Copy,
  Download,
  FileText,
  Folder,
  FolderSync,
  GitCommit,
  LineChart,
  RotateCcw,
  Square,
  Table2,
  Terminal,
  X,
} from 'lucide-react';
import { api } from '../api';
import { interpolate, useI18n } from '../i18n';
import { cn } from '../lib/utils';
import type { Job, JobMetric, WorkerFileEntry } from '../types';
import {
  formatBytes,
  formatDuration,
  formatTimestamp,
  isOOMOrSigkill,
  isTerminalStatus,
  processLogLines,
} from '../utils';
import type { Theme } from '../hooks/useTheme';
import { JobStatusBadge } from './StatusBadge';
import { MetricsPlot } from './MetricsPlot';
import { Badge } from './ui/badge';
import { Button } from './ui/button';
import { Card } from './ui/card';
import { ProgressBar } from './ui/progress';
import { Tabs, TabsList, TabsTrigger } from './ui/tabs';
import { Tooltip, TooltipContent, TooltipTrigger } from './ui/tooltip';

interface JobDetailViewProps {
  job: Job;
  theme: Theme;
  onClose: () => void;
  onRefresh: () => void;
}

type DetailTab = 'logs' | 'messages' | 'metrics' | 'files';
type LogLevelFilter = 'all' | 'warn' | 'error';

const ERROR_LOG_RE = /\b(?:ERROR|FATAL|CRITICAL)\b|Traceback|Exception|[A-Z][A-Za-z0-9]*Error\b/;
const WARN_LOG_RE = /\b(?:WARN|WARNING)\b/i;

export function JobDetailView({ job, theme, onClose, onRefresh }: JobDetailViewProps) {
  const { t } = useI18n();
  const [tab, setTab] = useState<DetailTab>('logs');
  const [gitOpen, setGitOpen] = useState(false);
  const [syncOpen, setSyncOpen] = useState(false);
  const [cmdOpen, setCmdOpen] = useState(false);
  const [copiedCmd, setCopiedCmd] = useState(false);

  // Logs state
  const [rawLogs, setRawLogs] = useState('');
  const [logError, setLogError] = useState('');
  const [autoScroll, setAutoScroll] = useState(true);
  const [logLevelFilter, setLogLevelFilter] = useState<LogLevelFilter>('all');
  const logContainerRef = useRef<HTMLDivElement>(null);

  // Metrics state
  const [metrics, setMetrics] = useState<JobMetric[]>([]);
  const [metricsView, setMetricsView] = useState<'chart' | 'table'>('chart');

  // Files state
  const [currentPath, setCurrentPath] = useState('');
  const [fileEntries, setFileEntries] = useState<WorkerFileEntry[]>([]);
  const [filesError, setFilesError] = useState('');

  // Live duration tick
  const [nowSec, setNowSec] = useState(() => Math.floor(Date.now() / 1000));
  useEffect(() => {
    if (isTerminalStatus(job.status)) return;
    const timer = window.setInterval(() => setNowSec(Math.floor(Date.now() / 1000)), 1000);
    return () => window.clearInterval(timer);
  }, [job.status]);

  // Reset per-job state when job.id changes
  useEffect(() => {
    setRawLogs('');
    setLogError('');
    setAutoScroll(true);
    setLogLevelFilter('all');
    setMetrics([]);
    setMetricsView('chart');
    setCurrentPath('');
    setFileEntries([]);
    setFilesError('');
  }, [job.id]);

  // Logs streaming via SSE with fallback to fetch
  useEffect(() => {
    if (tab !== 'logs') return;
    if (!job.execution_id || !job.assigned_node) {
      setRawLogs('');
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
  }, [tab, job.id, job.execution_id, job.assigned_node, job.status]);

  const logLines = useMemo(() => processLogLines(rawLogs), [rawLogs]);

  const filteredLogLines = useMemo(() => {
    if (logLevelFilter === 'all') return logLines;
    return logLines.filter((line) => {
      if (ERROR_LOG_RE.test(line)) return true;
      if (logLevelFilter === 'warn' && WARN_LOG_RE.test(line)) return true;
      return false;
    });
  }, [logLines, logLevelFilter]);

  useEffect(() => {
    if (autoScroll && logContainerRef.current) {
      logContainerRef.current.scrollTop = logContainerRef.current.scrollHeight;
    }
  }, [filteredLogLines, autoScroll]);

  const handleLogScroll = () => {
    const el = logContainerRef.current;
    if (!el) return;
    const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 28;
    setAutoScroll(atBottom);
  };

  // Metrics fetch & refresh while running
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

  // Files fetch
  const loadFiles = useCallback(
    async (path: string) => {
      setFilesError('');
      try {
        const res = await api.listJobFiles(job.id, path);
        setCurrentPath(res.path);
        setFileEntries(res.entries ?? []);
      } catch (err) {
        setFilesError(err instanceof Error ? err.message : 'Unable to list worker files');
        setFileEntries([]);
      }
    },
    [job.id],
  );

  useEffect(() => {
    if (tab !== 'files') return;
    loadFiles(currentPath);
  }, [tab, currentPath, loadFiles]);

  const triggerDownload = (url: string) => {
    const link = document.createElement('a');
    link.href = url;
    link.download = '';
    document.body.appendChild(link);
    link.click();
    link.remove();
  };

  const oom = job.status === 'failed' && isOOMOrSigkill(job);

  const messageEntries = useMemo(
    () =>
      metrics
        .filter((m): m is JobMetric & { message: string } =>
          Boolean(m.message && m.message.trim() !== ''),
        )
        .sort((a, b) => b.created_at - a.created_at || b.id - a.id),
    [metrics],
  );

  useEffect(() => {
    if (tab === 'messages' && messageEntries.length === 0) {
      setTab('logs');
    }
  }, [tab, messageEntries.length]);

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

  return (
    <Card className="flex h-full min-h-0 flex-col overflow-hidden">
      {/* Header */}
      <div className="flex shrink-0 flex-wrap items-start justify-between gap-3 border-b border-[var(--border-hairline)] px-5 py-3.5">
        <div className="min-w-0 flex-1 space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <JobStatusBadge status={job.status} />
            <h2 className="truncate text-sm font-semibold text-[var(--text-primary)]">{job.name}</h2>
            <span className="font-mono text-xs text-[var(--text-muted)]">{job.id}</span>
          </div>
          <div className="flex items-center gap-2">
            <code className="min-w-0 flex-1 truncate font-mono text-xs text-[var(--text-secondary)]">
              {job.command.join(' ')}
            </code>
            <Button
              size="xs"
              variant="ghost"
              onClick={() => setCmdOpen((v) => !v)}
              className="shrink-0 text-[var(--text-muted)] hover:text-[var(--text-primary)]"
            >
              <Terminal className="h-3 w-3" />
              {cmdOpen ? t.jobDetail.hideFullCommand : t.jobDetail.viewFullCommand}
            </Button>
          </div>
          {cmdOpen && (
            <div className="relative mt-2 rounded-lg border border-[var(--border-hairline)] bg-[var(--code-bg)] p-2.5 pr-9">
              <pre className="max-h-36 overflow-auto whitespace-pre-wrap break-all font-mono text-[11px] leading-relaxed text-[var(--text-primary)]">
                {job.command.join(' ')}
              </pre>
              <Tooltip>
                <TooltipTrigger asChild>
                  <Button
                    size="icon-sm"
                    variant="ghost"
                    onClick={() => {
                      navigator.clipboard?.writeText(job.command.join(' '));
                      setCopiedCmd(true);
                      window.setTimeout(() => setCopiedCmd(false), 1500);
                    }}
                    className="absolute right-1.5 top-1.5"
                  >
                    {copiedCmd ? (
                      <Check className="h-3.5 w-3.5 text-emerald-500" />
                    ) : (
                      <Copy className="h-3.5 w-3.5" />
                    )}
                  </Button>
                </TooltipTrigger>
                <TooltipContent>
                  {copiedCmd ? t.jobDetail.copied : t.jobDetail.copyCommand}
                </TooltipContent>
              </Tooltip>
            </div>
          )}
          {job.progress && (
            <ProgressBar
              percent={job.progress.percent}
              step={job.progress.step}
              message={job.progress.message}
              stepLabel={t.batches.step}
              className="pt-1.5"
            />
          )}
        </div>

        <div className="flex shrink-0 items-center gap-1.5">
          {!isTerminalStatus(job.status) ? (
            <Button
              size="sm"
              variant="destructive"
              onClick={async () => {
                await api.cancelJob(job.id);
                onRefresh();
              }}
            >
              <Square className="h-3 w-3" />
              {t.batches.cancel}
            </Button>
          ) : (
            <Button
              size="sm"
              variant="outline"
              onClick={async () => {
                await api.retryJob(job.id);
                onRefresh();
              }}
            >
              <RotateCcw className="h-3 w-3" />
              {t.batches.retry}
            </Button>
          )}
          <Tooltip>
            <TooltipTrigger asChild>
              <Button
                size="icon-sm"
                variant="ghost"
                onClick={onClose}
                aria-label={t.jobDetail.close}
              >
                <X className="h-4 w-4" />
              </Button>
            </TooltipTrigger>
            <TooltipContent>{t.jobDetail.close}</TooltipContent>
          </Tooltip>
        </div>
      </div>

      {/* Metadata Grid */}
      <div className="grid shrink-0 grid-cols-2 gap-3 border-b border-[var(--border-hairline)] bg-[var(--bg-subtle)]/40 px-5 py-2.5 text-xs sm:grid-cols-4">
        <div>
          <div className="text-[11px] text-[var(--text-muted)]">{t.jobDetail.nodeAndGpus}</div>
          <div className="mt-0.5 truncate font-mono text-[var(--text-primary)]">
            {job.assigned_node || t.jobDetail.unassigned}
            {job.assigned_gpus?.length > 0 && (
              <span className="ml-1 text-[var(--text-muted)]">
                ({job.assigned_gpus.length} {t.batches.gpuUnit})
              </span>
            )}
          </div>
        </div>
        <div>
          <div className="text-[11px] text-[var(--text-muted)]">{t.jobDetail.attempt}</div>
          <div className="mt-0.5 tabular-nums text-[var(--text-primary)]">
            #{job.attempt} <span className="text-[var(--text-muted)]">/ {job.max_retries + 1}</span>
          </div>
        </div>
        <div>
          <div className="text-[11px] text-[var(--text-muted)]">{t.jobDetail.elapsed}</div>
          <div className="mt-0.5 tabular-nums text-[var(--text-primary)]">
            {formatDuration(job.started_at, job.finished_at, nowSec)}
          </div>
        </div>
        <div>
          <div className="text-[11px] text-[var(--text-muted)]">{t.jobDetail.started}</div>
          <div className="mt-0.5 tabular-nums text-[var(--text-primary)]">
            {formatTimestamp(job.started_at)}
          </div>
        </div>
      </div>

      {/* Failure / OOM Banner */}
      {(job.failure_reason || oom) && (
        <div
          className={`flex shrink-0 items-start gap-2.5 border-b border-[var(--border-hairline)] px-5 py-2 text-xs ${
            oom
              ? 'bg-rose-500/12 text-rose-700 dark:text-rose-300'
              : 'bg-amber-500/10 text-amber-800 dark:text-amber-300'
          }`}
        >
          <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
          <div className="min-w-0">
            {oom && (
              <span className="mr-2 rounded bg-rose-600 px-1.5 py-0.5 text-[10px] font-bold uppercase tracking-wide text-white">
                {t.jobDetail.oomBanner}
              </span>
            )}
            <span className="font-mono break-all">
              {job.failure_reason || `${t.jobDetail.exitCode} ${job.exit_code}`}
            </span>
          </div>
        </div>
      )}

      {/* Collapsible Git Snapshot */}
      {job.git_commit && (
        <div className="shrink-0 border-b border-[var(--border-hairline)] px-5 py-2">
          <button
            type="button"
            onClick={() => setGitOpen((v) => !v)}
            className="flex items-center gap-2 text-xs text-[var(--text-secondary)] hover:text-[var(--text-primary)] cursor-pointer"
          >
            {gitOpen ? <ChevronDown className="h-3.5 w-3.5" /> : <ChevronRight className="h-3.5 w-3.5" />}
            <GitCommit className="h-3.5 w-3.5 text-[var(--text-muted)]" />
            <span className="font-mono">{job.git_commit.slice(0, 10)}</span>
            {job.git_dirty && (
              <Badge variant="warning" className="rounded px-1.5 py-0 text-[10px]">
                {t.jobDetail.dirtyDiff}
              </Badge>
            )}
          </button>
          {gitOpen && (
            <div className="mt-2 rounded-lg border border-[var(--border-hairline)] bg-[var(--code-bg)] p-3">
              <div className="mb-1.5 font-mono text-[11px] text-[var(--text-muted)]">
                {t.jobDetail.commit}: {job.git_commit}
              </div>
              {job.git_diff ? (
                <pre className="max-h-48 overflow-auto font-mono text-[11px] leading-relaxed text-[var(--text-primary)]">
                  {job.git_diff}
                </pre>
              ) : (
                <div className="text-[11px] text-[var(--text-muted)]">{t.jobDetail.cleanTree}</div>
              )}
            </div>
          )}
        </div>
      )}

      {/* Tabs Bar */}
      <div className="shrink-0 border-b border-[var(--border-hairline)] px-5 py-2">
        <Tabs
          value={tab}
          onValueChange={(v) => setTab(v as DetailTab)}
          className="flex flex-wrap items-center justify-between gap-2"
        >
          <TabsList>
            <TabsTrigger value="logs">{t.jobDetail.tabLogs}</TabsTrigger>
            {messageEntries.length > 0 && (
              <TabsTrigger value="messages">
                <span>{t.jobDetail.tabMessages}</span>
                <span className="rounded-full bg-[var(--bg-subtle)] px-1.5 py-0.5 font-mono text-[10px] leading-none tabular-nums text-[var(--text-muted)]">
                  {messageEntries.length}
                </span>
              </TabsTrigger>
            )}
            <TabsTrigger value="metrics">{t.jobDetail.tabMetrics}</TabsTrigger>
            <TabsTrigger value="files">{t.jobDetail.tabFiles}</TabsTrigger>
          </TabsList>

          {/* Contextual right-side tab action bar */}
          <div className="flex h-8 items-center gap-1">
            {tab === 'logs' && (
              <div className="inline-flex h-7 items-center gap-0.5 rounded-lg bg-[var(--bg-subtle)]/70 p-0.5">
                {(
                  [
                    ['all', t.jobDetail.logLevelAll],
                    ['warn', t.jobDetail.logLevelWarn],
                    ['error', t.jobDetail.logLevelError],
                  ] as const
                ).map(([level, label]) => {
                  const active = logLevelFilter === level;
                  return (
                    <button
                      key={level}
                      type="button"
                      onClick={() => setLogLevelFilter(level)}
                      className={cn(
                        'inline-flex h-6 items-center rounded-md px-2 text-[11px] font-medium transition-colors cursor-pointer select-none',
                        active
                          ? 'bg-[var(--bg-surface)] text-[var(--text-primary)] shadow-xs'
                          : 'text-[var(--text-muted)] hover:text-[var(--text-primary)]',
                      )}
                    >
                      {label}
                    </button>
                  );
                })}
              </div>
            )}

            {tab === 'metrics' && (
              <div className="flex items-center gap-1">
                <Tooltip>
                  <TooltipTrigger asChild>
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon-sm"
                      aria-label={t.jobDetail.viewChart}
                      onClick={() => setMetricsView('chart')}
                      className={cn(
                        metricsView === 'chart'
                          ? 'bg-zinc-900 text-zinc-50 hover:bg-zinc-800 hover:text-zinc-50 dark:bg-zinc-100 dark:text-zinc-900 dark:hover:bg-zinc-200 dark:hover:text-zinc-900'
                          : 'text-[var(--text-muted)]',
                      )}
                    >
                      <LineChart className="h-3.5 w-3.5" />
                    </Button>
                  </TooltipTrigger>
                  <TooltipContent>{t.jobDetail.viewChart}</TooltipContent>
                </Tooltip>

                <Tooltip>
                  <TooltipTrigger asChild>
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon-sm"
                      aria-label={t.jobDetail.viewTable}
                      onClick={() => setMetricsView('table')}
                      className={cn(
                        metricsView === 'table'
                          ? 'bg-zinc-900 text-zinc-50 hover:bg-zinc-800 hover:text-zinc-50 dark:bg-zinc-100 dark:text-zinc-900 dark:hover:bg-zinc-200 dark:hover:text-zinc-900'
                          : 'text-[var(--text-muted)]',
                      )}
                    >
                      <Table2 className="h-3.5 w-3.5" />
                    </Button>
                  </TooltipTrigger>
                  <TooltipContent>{t.jobDetail.viewTable}</TooltipContent>
                </Tooltip>
              </div>
            )}
          </div>
        </Tabs>
      </div>

      {/* Tab Body (internal scroll container) */}
      <div className="relative flex min-h-0 flex-1 flex-col overflow-hidden p-4">
        {tab === 'logs' && (
          <div className="relative flex min-h-0 flex-1 flex-col">
            {logError && (
              <div className="mb-2 shrink-0 rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-600 dark:text-rose-300">
                {logError}
              </div>
            )}
            <div
              ref={logContainerRef}
              onScroll={handleLogScroll}
              className="min-h-0 flex-1 overflow-auto rounded-lg border border-[var(--border-hairline)] bg-[var(--log-bg)] p-3 font-mono text-[11.5px] leading-5 text-[var(--text-primary)]"
            >
              {logLines.length === 0 || (logLines.length === 1 && logLines[0] === '') ? (
                <span className="text-[var(--text-muted)]">
                  {job.execution_id ? t.jobDetail.waitingLogs : t.jobDetail.notStartedLogs}
                </span>
              ) : filteredLogLines.length === 0 ? (
                <span className="text-[var(--text-muted)]">{t.jobDetail.noMatchingLogs}</span>
              ) : (
                filteredLogLines.map((line, i) => (
                  <div key={i} className="whitespace-pre-wrap break-all">
                    {line || '\u00A0'}
                  </div>
                ))
              )}
            </div>
            {!autoScroll && (
              <Button
                size="sm"
                variant="outline"
                onClick={() => {
                  setAutoScroll(true);
                  if (logContainerRef.current) {
                    logContainerRef.current.scrollTop = logContainerRef.current.scrollHeight;
                  }
                }}
                className="absolute bottom-3 right-4 rounded-full shadow-md"
              >
                <ArrowDown className="h-3 w-3" />
                {t.jobDetail.resumeAutoScroll}
              </Button>
            )}
          </div>
        )}

        {tab === 'messages' && messageEntries.length > 0 && (
          <div className="min-h-0 flex-1 space-y-4 overflow-y-auto pr-1">
            {/* Latest message card */}
            {(() => {
              const latest = messageEntries[0];
              const hasPercent =
                typeof latest.percent === 'number' && Number.isFinite(latest.percent);
              return (
                <div className="rounded-lg border border-[var(--border-hairline)] border-l-2 border-l-[var(--accent)] bg-[var(--bg-subtle)]/40 px-4 py-3">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <span className="inline-flex items-center rounded-md bg-[var(--accent-soft)] px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wide text-[var(--accent)]">
                      {t.jobDetail.latestMessage}
                    </span>
                    <div className="flex flex-wrap items-center gap-2.5 font-mono text-[11px] tabular-nums text-[var(--text-muted)]">
                      {latest.step !== undefined && (
                        <span className="text-[var(--text-secondary)]">
                          {t.batches.step} {latest.step}
                        </span>
                      )}
                      {hasPercent && (
                        <span className="text-[var(--text-secondary)]">
                          {Math.min(100, Math.max(0, latest.percent!)).toFixed(1)}%
                        </span>
                      )}
                      <span>{formatTimestamp(latest.created_at)}</span>
                    </div>
                  </div>
                  <p className="mt-2 whitespace-pre-wrap break-words text-xs font-medium leading-relaxed text-[var(--text-primary)]">
                    {latest.message}
                  </p>
                </div>
              );
            })()}

            {/* Earlier messages timeline */}
            {messageEntries.length > 1 && (
              <div className="space-y-2.5">
                <div className="text-[11px] font-semibold uppercase tracking-wider text-[var(--text-muted)]">
                  {t.jobDetail.earlierMessages}
                </div>
                <div className="ml-1.5 space-y-3 border-l border-[var(--border-hairline)] pl-4">
                  {messageEntries.slice(1).map((entry) => (
                    <div key={entry.id} className="relative space-y-1">
                      <span
                        aria-hidden="true"
                        className="absolute -left-[20.5px] top-1.5 h-2 w-2 rounded-full border border-[var(--border-strong)] bg-[var(--bg-surface)]"
                      />
                      <div className="flex flex-wrap items-center gap-2 font-mono text-[11px] tabular-nums text-[var(--text-muted)]">
                        <span>{formatTimestamp(entry.created_at)}</span>
                        {entry.step !== undefined && (
                          <span className="rounded bg-[var(--bg-subtle)] px-1.5 py-0.5 text-[10px] text-[var(--text-secondary)]">
                            {t.batches.step} {entry.step}
                          </span>
                        )}
                      </div>
                      <p className="whitespace-pre-wrap break-words text-xs leading-relaxed text-[var(--text-secondary)]">
                        {entry.message}
                      </p>
                    </div>
                  ))}
                </div>
              </div>
            )}
          </div>
        )}

        {tab === 'metrics' && (
          <div className="min-h-0 flex-1 space-y-3 overflow-y-auto pr-1">
            {testSummaryEntries.length > 0 && (
              <div className="rounded-xl border border-[var(--border-hairline)] bg-[var(--bg-subtle)]/40 px-4 py-3">
                <div className="mb-2 text-[11px] font-semibold uppercase tracking-wider text-[var(--text-muted)]">
                  {t.metrics.testSummary}
                </div>
                <div className="flex flex-wrap gap-x-6 gap-y-2">
                  {testSummaryEntries.map(([key, val]) => (
                    <div key={key} className="min-w-[80px]">
                      <div className="font-mono text-[10px] text-[var(--text-muted)]">{key}</div>
                      <div className="font-mono text-sm font-semibold tabular-nums text-[var(--text-primary)]">
                        {val.toPrecision(5)}
                      </div>
                    </div>
                  ))}
                </div>
              </div>
            )}
            <MetricsPlot metrics={curveMetrics} theme={theme} viewMode={metricsView} />
          </div>
        )}

        {tab === 'files' && (
          <div className="min-h-0 flex-1 space-y-4 overflow-y-auto pr-1">
            {job.sync_summary && (
              <div className="overflow-hidden rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-subtle)]/30">
                {job.sync_summary.skipped_local ? (
                  <div className="flex items-center justify-between gap-2 px-3 py-2 text-xs">
                    <span className="flex items-center gap-2 font-medium text-[var(--text-secondary)]">
                      <FolderSync className="h-3.5 w-3.5 text-[var(--text-muted)]" />
                      {t.jobDetail.syncedCode}
                    </span>
                    <span className="text-[11px] text-[var(--text-muted)]">
                      {t.jobDetail.skippedLocal}
                    </span>
                  </div>
                ) : (
                  (() => {
                    const uploaded = job.sync_summary.uploaded ?? [];
                    const deleted = job.sync_summary.deleted ?? [];
                    const hasChanges = uploaded.length > 0 || deleted.length > 0;
                    return (
                      <div>
                        <button
                          type="button"
                          onClick={() => hasChanges && setSyncOpen((v) => !v)}
                          className={`flex w-full items-center justify-between gap-2 px-3 py-2 text-xs ${
                            hasChanges ? 'cursor-pointer hover:bg-[var(--bg-hover)]/40' : ''
                          }`}
                        >
                          <span className="flex items-center gap-2 font-medium text-[var(--text-secondary)]">
                            {hasChanges ? (
                              syncOpen ? (
                                <ChevronDown className="h-3.5 w-3.5 text-[var(--text-muted)]" />
                              ) : (
                                <ChevronRight className="h-3.5 w-3.5 text-[var(--text-muted)]" />
                              )
                            ) : (
                              <FolderSync className="h-3.5 w-3.5 text-[var(--text-muted)]" />
                            )}
                            {t.jobDetail.syncedCode}
                          </span>
                          <div className="flex items-center gap-1.5 tabular-nums text-[10px] font-medium">
                            {!hasChanges ? (
                              <span className="text-[var(--text-muted)]">
                                {t.jobDetail.noSyncChanges}
                              </span>
                            ) : (
                              <>
                                {uploaded.length > 0 && (
                                  <span className="rounded-full bg-emerald-500/10 px-2 py-0.5 text-emerald-700 dark:text-emerald-300">
                                    {interpolate(t.jobDetail.uploadedCount, {
                                      n: uploaded.length,
                                    })}
                                  </span>
                                )}
                                {deleted.length > 0 && (
                                  <span className="rounded-full bg-rose-500/10 px-2 py-0.5 text-rose-700 dark:text-rose-300">
                                    {interpolate(t.jobDetail.deletedCount, {
                                      n: deleted.length,
                                    })}
                                  </span>
                                )}
                              </>
                            )}
                          </div>
                        </button>
                        {syncOpen && hasChanges && (
                          <div className="max-h-48 overflow-y-auto border-t border-[var(--border-hairline)] bg-[var(--code-bg)] px-3 py-2 font-mono text-[11px] leading-5">
                            {uploaded.map((file) => (
                              <div
                                key={`up-${file}`}
                                className="truncate text-emerald-700 dark:text-emerald-300"
                              >
                                + {file}
                              </div>
                            ))}
                            {deleted.map((file) => (
                              <div
                                key={`del-${file}`}
                                className="truncate text-rose-700 dark:text-rose-300"
                              >
                                - {file}
                              </div>
                            ))}
                          </div>
                        )}
                      </div>
                    );
                  })()
                )}
              </div>
            )}

            {job.artifacts && job.artifacts.length > 0 && (
              <div>
                <h3 className="mb-2 text-xs font-semibold text-[var(--text-secondary)]">
                  {t.jobDetail.collectedArtifacts}
                </h3>
                <div className="divide-y divide-[var(--border-hairline)] rounded-lg border border-[var(--border-hairline)]">
                  {job.artifacts.map((art) => (
                    <div
                      key={art.path}
                      className="flex items-center justify-between px-3 py-2 text-xs"
                    >
                      <span className="flex items-center gap-2 font-mono text-[var(--text-primary)]">
                        <FileText className="h-3.5 w-3.5 text-[var(--text-muted)]" />
                        {art.path}
                      </span>
                      <div className="flex items-center gap-3">
                        <span className="tabular-nums text-[11px] text-[var(--text-muted)]">
                          {formatBytes(art.size_bytes)}
                        </span>
                        <Button
                          variant="ghost"
                          size="sm"
                          onClick={() =>
                            triggerDownload(api.downloadJobFileUrl(job.id, `artifacts/${art.path}`))
                          }
                        >
                          <Download className="h-3 w-3" />
                          {t.jobDetail.download}
                        </Button>
                      </div>
                    </div>
                  ))}
                </div>
              </div>
            )}

            <div>
              <div className="mb-2 flex items-center justify-between">
                <h3 className="text-xs font-semibold text-[var(--text-secondary)]">
                  {t.jobDetail.remoteOutputDir}
                  {currentPath && (
                    <span className="ml-2 font-mono font-normal text-[var(--text-muted)]">
                      /{currentPath}
                    </span>
                  )}
                </h3>
                {currentPath && (
                  <Button
                    variant="ghost"
                    size="xs"
                    onClick={() => {
                      const parts = currentPath.split('/').filter(Boolean);
                      parts.pop();
                      setCurrentPath(parts.join('/'));
                    }}
                  >
                    {t.jobDetail.upOneLevel}
                  </Button>
                )}
              </div>

              {filesError ? (
                <div className="rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-subtle)]/50 px-4 py-6 text-center text-xs text-[var(--text-muted)]">
                  {filesError}
                </div>
              ) : fileEntries.length === 0 ? (
                <div className="rounded-lg border border-dashed border-[var(--border-hairline)] px-4 py-6 text-center text-xs text-[var(--text-muted)]">
                  {t.jobDetail.noFiles}
                </div>
              ) : (
                <div className="divide-y divide-[var(--border-hairline)] rounded-lg border border-[var(--border-hairline)]">
                  {fileEntries.map((entry) => (
                    <div
                      key={entry.path}
                      className="flex items-center justify-between px-3 py-2 text-xs hover:bg-[var(--bg-hover)]/50"
                    >
                      {entry.is_dir ? (
                        <button
                          type="button"
                          onClick={() => setCurrentPath(entry.path)}
                          className="flex items-center gap-2 font-mono font-medium text-[var(--text-primary)] hover:text-[var(--text-secondary)] cursor-pointer"
                        >
                          <Folder className="h-3.5 w-3.5 text-[var(--text-muted)]" />
                          {entry.name}/
                        </button>
                      ) : (
                        <span className="flex items-center gap-2 font-mono text-[var(--text-primary)]">
                          <FileText className="h-3.5 w-3.5 text-[var(--text-muted)]" />
                          {entry.name}
                        </span>
                      )}
                      <div className="flex items-center gap-3">
                        {!entry.is_dir && (
                          <>
                            <span className="tabular-nums text-[11px] text-[var(--text-muted)]">
                              {formatBytes(entry.size_bytes)}
                            </span>
                            <Button
                              variant="ghost"
                              size="sm"
                              onClick={() =>
                                triggerDownload(api.downloadJobFileUrl(job.id, entry.path))
                              }
                            >
                              <Download className="h-3 w-3" />
                              {t.jobDetail.download}
                            </Button>
                          </>
                        )}
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>
        )}
      </div>
    </Card>
  );
}
