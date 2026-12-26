import { useEffect, useState } from 'react';
import { ArrowLeft, Copy, LineChart, Pencil, Table2 } from 'lucide-react';
import { QueueReasons } from './QueueReasons';
import { RunDetails } from './job-detail/RunDetails';
import { EditJobDialog } from './job-detail/EditJobDialog';
import { canEditJob } from '../jobConfig';
import { api } from '../api';
import { interpolate, useI18n } from '../i18n';
import { useChartPrefs } from '../hooks/useChartPrefs';
import type { RowActions } from '../hooks/useRowActions';
import { JobActions } from './JobActions';
import { FailureAlert } from './job-detail/FailureAlert';
import { JobActivity } from './JobActivity';
import { TemporaryBadge } from './TemporaryBadge';
import type { Batch, Job, JobAttempt, Node } from '../types';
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

interface JobDetailViewProps {
  actions: RowActions;
  job: Job;
  nodes: Node[];
  batch?: Batch;
  connected: boolean;
  onClose: () => void;
  onCopyJob?: (job: Job) => void;
  onRefresh: () => void;
}

type DetailTab = 'logs' | 'messages' | 'metrics' | 'files';

export function JobDetailView({ actions, job, nodes, batch, connected, onClose, onCopyJob, onRefresh }: JobDetailViewProps) {
  const { t } = useI18n();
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

  useEffect(() => {
    if (tab === 'messages' && messageEntries.length === 0) {
      setTab('logs');
    }
  }, [tab, messageEntries.length]);

  return (
    <Card className="@container flex h-full min-h-0 flex-col overflow-y-auto">
      <div className="flex shrink-0 flex-col gap-1.5 border-b border-[var(--border-hairline)] px-3 py-2.5 @min-[520px]:px-4">
        <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2 gap-y-1 @min-[640px]:grid-cols-[minmax(0,1fr)_auto_auto]">
          <div className="contents @min-[640px]:flex @min-[640px]:flex-wrap @min-[640px]:items-center @min-[640px]:gap-x-3 @min-[640px]:gap-y-1">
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
              <h2 className="line-clamp-2 min-w-0 text-sm font-semibold [overflow-wrap:anywhere]" title={job.name}>
                {job.name}
              </h2>
            </div>
            <div className="col-start-1 row-start-2 flex min-w-0 flex-wrap items-center gap-1.5">
              <JobStatusBadge status={job.status} restarting={job.restarting} requeuing={job.requeuing} />
              {!!batch?.ttl_sec && <TemporaryBadge batch={batch} />}
              {job.priority !== 0 && <PriorityBadge priority={job.priority} />}
              {job.attempt > 1 && (tab === 'files' || previous || !history.length) && (
                <span className="text-[11px] text-[var(--text-muted)]">{interpolate(t.batches.retryCount, { n: job.attempt })}</span>
              )}
            </div>
            <div className="col-span-full row-start-3 flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-[11px] text-[var(--text-muted)] empty:hidden">
              <JobActivity job={job} node={node} connected={connected} />
            </div>
          </div>
          <div className="col-start-2 row-start-1 flex items-center justify-end gap-1 pointer-coarse:[&>button]:min-h-10 pointer-coarse:[&>button]:min-w-10">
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
          </div>
          <div className="col-start-2 row-start-2 flex items-center justify-end gap-1 empty:hidden @min-[640px]:col-start-3 @min-[640px]:row-start-1">
            <JobActions job={job} purgePending={purgePending} actions={actions} />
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

      {(!previous || tab === 'files') && <FailureAlert job={job} />}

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
