import { useEffect, useState } from 'react';
import { AlertTriangle, ArrowLeft, Copy, LineChart, Pencil, RotateCcw, Table2 } from 'lucide-react';
import { QueueReasons } from './QueueReasons';
import { RunDetails } from './job-detail/RunDetails';
import { EditJobDialog } from './job-detail/EditJobDialog';
import { canEditJob } from '../jobConfig';
import { api } from '../api';
import { interpolate, useI18n } from '../i18n';
import { useChartPrefs } from '../hooks/useChartPrefs';
import { CancelJobButton } from './CancelJobButton';
import { RestartJobButton } from './RestartJobButton';
import { JobActivity } from './JobActivity';
import { TemporaryBadge } from './TemporaryBadge';
import type { Batch, Job, JobAttempt, Node } from '../types';
import { canCancelJob, canRestartJob, isOOMOrSigkill, isTerminalStatus, isWriteRestricted } from '../utils';
import { useJobLogs, useJobMetrics } from '../hooks/useJobData';
import { FilesPanel } from './job-detail/FilesPanel';
import { allLogs } from '../logViewer';
import { AttemptPicker } from './job-detail/AttemptPicker';
import { LogsPanel } from './job-detail/LogsPanel';
import { MessagesPanel } from './job-detail/MessagesPanel';
import { MetricsPanel } from './job-detail/MetricsPanel';
import { JobStatusBadge, PriorityBadge } from './StatusBadge';
import { Button } from './ui/button';
import { Card } from './ui/card';
import { ProgressBar } from './ui/progress';
import { Tabs, TabsList, TabsTrigger } from './ui/tabs';
import { Hint } from './ui/tooltip';
import { errMessage, useFeedback } from './ui/feedback';

interface JobDetailViewProps {
  job: Job;
  nodes: Node[];
  batch?: Batch;
  connected: boolean;
  onClose: () => void;
  onCopyJob?: (job: Job) => void;
  onRefresh: () => void;
}

type DetailTab = 'logs' | 'messages' | 'metrics' | 'files';

export function JobDetailView({ job, nodes, batch, connected, onClose, onCopyJob, onRefresh }: JobDetailViewProps) {
  const { t } = useI18n();
  const feedback = useFeedback();
  const purgePending = batch?.purge_pending;
  const node = nodes.find(n => n.id === job.assigned_node);
  const [tab, setTab] = useState<DetailTab>('logs');
  const [editOpen, setEditOpen] = useState(false);
  const [currentPath, setCurrentPath] = useState('');
  const [syncOpen, setSyncOpen] = useState(false);

  const [history, setHistory] = useState<JobAttempt[]>([]);
  const [historyError, setHistoryError] = useState(false);
  const [attempt, setAttempt] = useState<number>();
  const previous = history.find((a) => a.attempt === attempt);
  const { logs, logError, logsLoading } = useJobLogs(
    job,
    tab === 'logs' && (!previous || previous.log_available),
    attempt,
  );
  const [logFilter, setLogFilter] = useState(allLogs);
  useEffect(() => setLogFilter(allLogs), [job.execution_id, attempt]);

  useEffect(() => {
    if (!job.attempt || (job.attempt === 1 && job.execution_id)) return;
    let active = true;
    api.listJobAttempts(job.id)
      .then((rows) => {
        if (!active) return;
        setHistory(rows);
        setHistoryError(false);
      })
      .catch(() => {
        if (active) setHistoryError(true);
      });
    return () => {
      active = false;
    };
  }, [job.id, job.attempt, job.execution_id]);

  // Metrics state
  const { metadata, curveMetrics, summaries, messageEntries, metricsLoading, metricsError } = useJobMetrics(job, attempt);
  const { prefs, updatePrefs, canEdit } = useChartPrefs();
  const [metricSlot, setMetricSlot] = useState<HTMLDivElement | null>(null);

  const oom = isOOMOrSigkill(job);
  const writeRestricted = isWriteRestricted(job);

  useEffect(() => {
    if (tab === 'messages' && messageEntries.length === 0) {
      setTab('logs');
    }
  }, [tab, messageEntries.length]);

  return (
    <Card className="@container flex h-full min-h-0 flex-col overflow-y-auto">
      <div className="flex shrink-0 flex-col gap-1.5 border-b border-[var(--border-hairline)] px-3 py-2.5 @min-[520px]:px-4">
        <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2 gap-y-1.5">
          <div className="contents @min-[540px]:flex @min-[540px]:flex-wrap @min-[540px]:items-center @min-[540px]:gap-x-4 @min-[540px]:gap-y-1.5">
            <div className="flex min-h-7 min-w-0 items-center gap-2">
              <Hint text={t.jobDetail.backToList}>
                <Button
                  type="button"
                  size="icon-sm"
                  variant="ghost"
                  onClick={onClose}
                  aria-label={t.jobDetail.backToList}
                  className="-ml-1 shrink-0 pointer-coarse:-ml-2 pointer-coarse:size-11"
                >
                  <ArrowLeft className="size-4 pointer-coarse:size-5" />
                </Button>
              </Hint>
              <JobStatusBadge status={job.status} restarting={job.restarting} requeuing={job.requeuing} />
              <h2 className="line-clamp-2 min-w-0 text-sm font-semibold [overflow-wrap:anywhere]">
                {job.name}
              </h2>
              {!!batch?.ttl_sec && <TemporaryBadge batch={batch} />}
              {job.priority !== 0 && <PriorityBadge priority={job.priority} />}
            </div>
            <div className="col-span-2 row-start-2 flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-[11px] text-[var(--text-muted)] empty:hidden">
              <JobActivity job={job} node={node} connected={connected} />
              {job.attempt > 1 && (tab === 'files' || previous || !history.length) && (
                <span>{interpolate(t.batches.retryCount, { n: job.attempt })}</span>
              )}
            </div>
          </div>
          <div className="col-start-2 row-start-1 flex items-center gap-1">
            {onCopyJob && (
              <Hint text={t.jobActions.copy}>
                <Button
                  type="button"
                  size="icon-sm"
                  variant="ghost"
                  aria-label={t.jobActions.copy}
                  onClick={() => onCopyJob(job)}
                  className="text-[var(--text-muted)] hover:text-[var(--text-primary)]"
                >
                  <Copy className="size-3.5" />
                </Button>
              </Hint>
            )}
            {!purgePending && canEditJob(job) && (
              <Hint text={t.jobConfig.edit}>
                <Button
                  type="button"
                  size="icon-sm"
                  variant="ghost"
                  aria-label={t.jobConfig.edit}
                  aria-haspopup="dialog"
                  onClick={() => setEditOpen(true)}
                  className="text-[var(--text-muted)] hover:text-[var(--text-primary)]"
                >
                  <Pencil className="size-3.5" />
                </Button>
              </Hint>
            )}
            <RunDetails job={job} purgePending={purgePending} nodes={nodes} onRefresh={onRefresh}
              selectedRevision={tab !== 'files' ? previous?.config_revision : undefined} />
            {!purgePending && (canRestartJob(job) || job.restarting) && (
              <RestartJobButton job={job} onRefresh={onRefresh} />
            )}
            {canCancelJob(job.status) && (
              <CancelJobButton job={job} onRefresh={onRefresh} />
            )}
            {!purgePending && isTerminalStatus(job.status) && (
              <Button
                size="sm"
                className="@max-[390px]:w-7 @max-[390px]:px-0"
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
                <span className="@max-[390px]:sr-only">{t.batches.retry}</span>
              </Button>
            )}
          </div>
        </div>
        <QueueReasons job={job} />
        {job.status === 'collecting' && (
          <p role="status" className="text-xs text-[var(--text-secondary)]">
            {job.exit_code !== undefined && `${t.jobDetail.exitCode} ${job.exit_code} · `}
            {t.jobDetail.collectingHint}
          </p>
        )}
        {job.status === 'running' && job.progress && (
          <ProgressBar key={job.execution_id} progress={job.progress} connected={connected} />
        )}
      </div>

      {/* Failure / OOM / Write Restriction Banner */}
      {(job.failure_reason || oom) && (
        <div
          className={`flex shrink-0 items-start gap-2.5 border-b border-[var(--border-hairline)] px-3 py-2 @min-[520px]:px-4 text-xs ${
            oom
              ? 'bg-rose-500/12 text-[var(--danger-text)]'
              : 'bg-amber-500/10 text-[var(--warning-text)]'
          }`}
        >
          <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
          <div className="min-w-0 space-y-1">
            <div>
              {oom && (
                <span className="mr-2 rounded bg-[var(--critical-bg)] px-1.5 py-0.5 text-[10px] font-bold uppercase tracking-wide text-[var(--critical-text)]">
                  {t.jobDetail.oomBanner}
                </span>
              )}
              {writeRestricted && (
                <span className="mr-2 rounded bg-amber-500/20 px-1.5 py-0.5 text-[10px] font-bold tracking-wide text-[var(--warning-text)]">
                  {t.jobDetail.writeRestrictedBanner}
                </span>
              )}
              <span className="font-mono break-all">
                {oom || writeRestricted
                  ? (job.exit_code !== undefined ? `${t.jobDetail.exitCode} ${job.exit_code}` : job.failure_reason)
                  : job.failure_reason}
              </span>
            </div>
            {writeRestricted && (
              <p className="text-[11px] leading-relaxed text-[var(--text-secondary)]">
                {t.jobDetail.writeRestrictedHint}
              </p>
            )}
          </div>
        </div>
      )}

      {/* Tabs Bar */}
      <div className="shrink-0 border-b border-[var(--border-hairline)] px-3 py-2 @min-[520px]:px-4">
        <Tabs
          value={tab}
          onValueChange={(v) => setTab(v as DetailTab)}
          className="flex flex-wrap items-center justify-between gap-2"
        >
          <TabsList className="max-w-full @max-[580px]:[&>button]:px-1.5 @max-[460px]:[&>button]:px-1">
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
            {tab !== 'files' && (
              <AttemptPicker job={job} history={history} selected={attempt} onChange={setAttempt} />
            )}
            {tab === 'metrics' && curveMetrics.length > 0 && (
              <div className="flex items-center gap-1">
                <div ref={setMetricSlot} className="min-w-0 empty:hidden" />
                {(['chart', 'table'] as const).map((mode) => {
                  const label = mode === 'chart' ? t.jobDetail.viewChart : t.jobDetail.viewTable;
                  const Icon = mode === 'chart' ? LineChart : Table2;
                  return (
                    <Hint key={mode} text={label}>
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-sm"
                        aria-label={label}
                        disabled={!canEdit}
                        aria-pressed={prefs.metricsView === mode}
                        onClick={() => updatePrefs({ metricsView: mode })}
                        className="text-[var(--text-muted)] aria-pressed:bg-[var(--accent-soft)] aria-pressed:text-[var(--accent)]"
                      >
                        <Icon className="h-3.5 w-3.5" />
                      </Button>
                    </Hint>
                  );
                })}
              </div>
            )}
          </div>
        </Tabs>
      </div>

      {/* Tab Body (internal scroll container) */}
      <div className="relative flex min-h-[min(16rem,55dvh)] flex-1 flex-col overflow-hidden p-2.5 @min-[520px]:p-4">
        {tab === 'logs' && (
          <LogsPanel
            key={attempt ?? 'current'}
            job={job}
            previous={previous}
            loading={logsLoading && (!previous || previous.log_available)}
            logs={logs}
            logError={logError || (historyError ? t.logViewer.historyError : '')}
            filter={logFilter}
            onFilter={setLogFilter}
          />
        )}

        {tab === 'messages' && messageEntries.length > 0 && (
          <MessagesPanel messageEntries={messageEntries} />
        )}

        {tab === 'metrics' && (
          <MetricsPanel
            loading={metricsLoading}
            error={metricsError}
            metadata={metadata}
            metricSlot={metricSlot}
            curveMetrics={curveMetrics}
            job={job}
            summaries={summaries}
            updatePrefs={updatePrefs}
            prefs={prefs}
          />
        )}

        {tab === 'files' && <FilesPanel job={job} currentPath={currentPath} setCurrentPath={setCurrentPath} syncOpen={syncOpen} onToggleSync={() => setSyncOpen((v) => !v)} />}
      </div>
      {editOpen && (
        <EditJobDialog
          job={job}
          nodes={nodes}
          onClose={() => setEditOpen(false)}
          onRefresh={onRefresh}
        />
      )}
    </Card>
  );
}
