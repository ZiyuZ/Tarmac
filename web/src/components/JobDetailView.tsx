import { useEffect, useState } from 'react';
import {
  AlertTriangle,
  Check,
  ChevronDown,
  ChevronRight,
  Copy,
  GitCommit,
  LineChart,
  RotateCcw,
  Square,
  Table2,
  Terminal,
  X,
} from 'lucide-react';
import { QueueReasons } from './QueueReasons';
import { api } from '../api';
import { interpolate, useI18n } from '../i18n';
import { cn } from '../lib/utils';
import type { Job } from '../types';
import {
  formatDuration,
  formatTimestamp,
  isOOMOrSigkill,
  isTerminalStatus,
} from '../utils';
import type { Theme } from '../hooks/useTheme';
import { useJobLogs, useJobMetrics } from '../hooks/useJobData';
import { FilesPanel } from './job-detail/FilesPanel';
import { LogsPanel, type LogLevelFilter } from './job-detail/LogsPanel';
import { MessagesPanel } from './job-detail/MessagesPanel';
import { MetricsPanel } from './job-detail/MetricsPanel';
import { JobStatusBadge } from './StatusBadge';
import { Badge } from './ui/badge';
import { Button } from './ui/button';
import { Card } from './ui/card';
import { ProgressBar } from './ui/progress';
import { Tabs, TabsList, TabsTrigger } from './ui/tabs';
import { Tooltip, TooltipContent, TooltipTrigger } from './ui/tooltip';
import { errMessage, useFeedback } from './ui/feedback';

interface JobDetailViewProps {
  job: Job;
  theme: Theme;
  onClose: () => void;
  onRefresh: () => void;
}

type DetailTab = 'logs' | 'messages' | 'metrics' | 'files';

export function JobDetailView({ job, theme, onClose, onRefresh }: JobDetailViewProps) {
  const { t } = useI18n();
  const feedback = useFeedback();
  const [tab, setTab] = useState<DetailTab>('logs');
  const [currentPath, setCurrentPath] = useState('');
  const [syncOpen, setSyncOpen] = useState(false);
  const [gitOpen, setGitOpen] = useState(false);
  const [cmdOpen, setCmdOpen] = useState(false);
  const [copiedCmd, setCopiedCmd] = useState(false);

  // Logs state
  const { logLines, logError } = useJobLogs(job, tab === 'logs');

  const [logLevelFilter, setLogLevelFilter] = useState<LogLevelFilter>('all');

  // Metrics state
  const { curveMetrics, testSummaryEntries, messageEntries } = useJobMetrics(job);
  const [metricsView, setMetricsView] = useState<'chart' | 'table'>('chart');

  // Live duration tick
  const [nowSec, setNowSec] = useState(() => Math.floor(Date.now() / 1000));
  useEffect(() => {
    if (isTerminalStatus(job.status)) return;
    const timer = window.setInterval(() => setNowSec(Math.floor(Date.now() / 1000)), 1000);
    return () => window.clearInterval(timer);
  }, [job.status]);

  const command = job.command.join(' ');
  const oom = job.status === 'failed' && isOOMOrSigkill(job);

  useEffect(() => {
    if (tab === 'messages' && messageEntries.length === 0) {
      setTab('logs');
    }
  }, [tab, messageEntries.length]);

  return (
    <Card className="@container flex h-full min-h-0 flex-col overflow-y-auto">
      {/* Header */}
      <div className="grid shrink-0 grid-cols-[minmax(0,1fr)_auto] items-start gap-x-2 gap-y-1 border-b border-[var(--border-hairline)] px-3 py-2.5 @min-[520px]:px-4 @min-[520px]:py-3">
        <div className="flex min-h-7 min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
          <JobStatusBadge status={job.status} />
          <h2 className="text-sm font-semibold [overflow-wrap:anywhere]">{job.name}</h2>
          <span className="font-mono text-[11px] text-[var(--text-muted)] [overflow-wrap:anywhere]">{job.id}</span>
        </div>
        <div className="flex shrink-0 items-center gap-1.5">
          {!isTerminalStatus(job.status) ? (
            <Button
              size="sm"
              variant="destructive"
              onClick={async () => {
                const ok = await feedback.confirm({
                  title: interpolate(t.common.cancelJobConfirm, { name: job.name || job.id }),
                  confirmLabel: t.common.cancelJobAction,
                  destructive: true,
                });
                if (!ok) return;
                try {
                  await api.cancelJob(job.id);
                  onRefresh();
                } catch (err) {
                  feedback.error(`${t.common.actionFailed}: ${errMessage(err)}`);
                }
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
                try {
                  await api.retryJob(job.id);
                  onRefresh();
                } catch (err) {
                  feedback.error(`${t.common.actionFailed}: ${errMessage(err)}`);
                }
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
        <div className="col-span-2 min-w-0 space-y-1">
          <button
            type="button"
            aria-expanded={cmdOpen}
            aria-label={cmdOpen ? t.jobDetail.hideFullCommand : t.jobDetail.viewFullCommand}
            title={cmdOpen ? t.jobDetail.hideFullCommand : t.jobDetail.viewFullCommand}
            onClick={() => setCmdOpen((v) => !v)}
            className="flex min-h-6 w-full cursor-pointer items-center gap-2 rounded text-left text-xs text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
          >
            <Terminal className="h-3.5 w-3.5 shrink-0" />
            {cmdOpen ? <span>{t.jobDetail.hideFullCommand}</span> : <code className="truncate">{command}</code>}
            {cmdOpen ? <ChevronDown className="h-3.5 w-3.5 shrink-0" /> : <ChevronRight className="h-3.5 w-3.5 shrink-0" />}
          </button>
          {cmdOpen && (
            <div className="relative mt-2 rounded-lg border border-[var(--border-hairline)] bg-[var(--code-bg)] p-2.5 pr-9">
              <pre className="max-h-36 overflow-auto whitespace-pre-wrap break-all font-mono text-[11px] leading-relaxed text-[var(--text-primary)]">
                {command}
              </pre>
              <Tooltip>
                <TooltipTrigger asChild>
                  <Button
                    size="icon-sm"
                    aria-label={copiedCmd ? t.jobDetail.copied : t.jobDetail.copyCommand}
                    variant="ghost"
                    onClick={() => {
                      navigator.clipboard?.writeText(command);
                      setCopiedCmd(true);
                      window.setTimeout(() => setCopiedCmd(false), 1500);
                    }}
                    className="absolute right-1.5 top-1.5"
                  >
                    {copiedCmd ? (
                      <Check className="h-3.5 w-3.5 text-[var(--success-text)]" />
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
          <QueueReasons job={job} />
          {job.progress && job.status !== 'queued' && (
            <ProgressBar
              percent={job.progress.percent}
              step={job.progress.step}
              message={job.progress.message}
              stepLabel={t.batches.step}
              className="pt-1.5"
            />
          )}
        </div>
      </div>

      {/* Metadata Grid */}
      <div className="grid shrink-0 grid-cols-2 gap-x-3 gap-y-1.5 border-b border-[var(--border-hairline)] bg-[var(--bg-subtle)]/40 px-3 py-2 text-xs @min-[520px]:grid-cols-4 @min-[520px]:px-4">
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
          className={`flex shrink-0 items-start gap-2.5 border-b border-[var(--border-hairline)] px-3 py-2 @min-[520px]:px-4 text-xs ${
            oom
              ? 'bg-rose-500/12 text-[var(--danger-text)]'
              : 'bg-amber-500/10 text-[var(--warning-text)]'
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
        <div className="shrink-0 border-b border-[var(--border-hairline)] px-3 py-2 @min-[520px]:px-4">
          <button
            type="button"
            aria-expanded={gitOpen}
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
              <div className="mb-1.5 break-all font-mono text-[11px] text-[var(--text-muted)]">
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
      <div className="shrink-0 border-b border-[var(--border-hairline)] px-3 py-2 @min-[520px]:px-4">
        <Tabs
          value={tab}
          onValueChange={(v) => setTab(v as DetailTab)}
          className="flex flex-wrap items-center justify-between gap-2"
        >
          <TabsList className="max-w-full @max-[440px]:w-full @max-[440px]:[&>button]:grow @max-[440px]:[&>button]:px-1.5">
            <TabsTrigger value="logs">{t.jobDetail.tabLogs}</TabsTrigger>
            {messageEntries.length > 0 && (
              <TabsTrigger value="messages" className="gap-1">
                <span>{t.jobDetail.tabMessages}</span>
                <span className="rounded-full bg-[var(--bg-subtle)] px-1.5 py-0.5 font-mono text-[10px] leading-none tabular-nums text-[var(--text-muted)]">
                  {messageEntries.length}
                </span>
              </TabsTrigger>
            )}
            <TabsTrigger value="metrics">{t.jobDetail.tabMetrics}</TabsTrigger>
            <TabsTrigger value="files" aria-label={t.jobDetail.tabFiles}>
              <span className="@max-[440px]:hidden">{t.jobDetail.tabFiles}</span>
              <span className="@min-[440px]:hidden">{t.jobDetail.tabFilesShort}</span>
            </TabsTrigger>
          </TabsList>

          {/* Contextual right-side tab action bar */}
          <div className="flex items-center gap-1 empty:hidden">
            {tab === 'logs' && (
              <Tabs
                value={logLevelFilter}
                onValueChange={(v) => setLogLevelFilter(v as 'all' | 'warn' | 'error')}
              >
                <TabsList className="h-7">
                  <TabsTrigger value="all" className="px-2 text-[11px]">
                    {t.jobDetail.logLevelAll}
                  </TabsTrigger>
                  <TabsTrigger value="warn" className="px-2 text-[11px]">
                    {t.jobDetail.logLevelWarn}
                  </TabsTrigger>
                  <TabsTrigger value="error" className="px-2 text-[11px]">
                    {t.jobDetail.logLevelError}
                  </TabsTrigger>
                </TabsList>
              </Tabs>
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
                      aria-pressed={metricsView === 'chart'}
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
                      aria-pressed={metricsView === 'table'}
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
      <div className="relative flex min-h-[min(16rem,55dvh)] flex-1 flex-col overflow-hidden p-2.5 @min-[520px]:p-4">
        {tab === 'logs' && (
          <LogsPanel job={job} logLines={logLines} logError={logError} levelFilter={logLevelFilter} />
        )}

        {tab === 'messages' && messageEntries.length > 0 && (
          <MessagesPanel messageEntries={messageEntries} />
        )}

        {tab === 'metrics' && (
          <MetricsPanel
            curveMetrics={curveMetrics}
            testSummaryEntries={testSummaryEntries}
            theme={theme}
            viewMode={metricsView}
          />
        )}

        {tab === 'files' && <FilesPanel job={job} currentPath={currentPath} setCurrentPath={setCurrentPath} syncOpen={syncOpen} onToggleSync={() => setSyncOpen((v) => !v)} />}
      </div>
    </Card>
  );
}
