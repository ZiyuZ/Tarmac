import { useEffect, useRef, useState } from 'react';
import {
  AlertTriangle,
  Archive,
  ArchiveRestore,
  ArrowUp,
  BarChart3,
  ChevronDown,
  ChevronRight,
  Cpu,
  Copy,
  FolderGit2,
  Info,
  Plus,
  RotateCcw,
  Search,
  X,
  Square,
} from 'lucide-react';
import { statuses, useBatchFilter } from '../hooks/useBatchFilter';
import { QueueReasons } from './QueueReasons';
import { api } from '../api';
import { interpolate, useI18n } from '../i18n';
import type { Batch, Job } from '../types';
import {
  formatDuration,
  formatRelativeTime,
  isOOMOrSigkill,
  isTerminalStatus,
} from '../utils';
import { errMessage, useFeedback } from './ui/feedback';
import { SavedFilters } from './SavedFilters';
import { SelectionBar, SelectionToggle, useJobSelection } from './JobSelection';
import { BatchCompareModal } from './BatchCompareModal';
import { JobStatusBadge, StatusDot } from './StatusBadge';
import { Badge } from './ui/badge';
import { Button } from './ui/button';
import { Card } from './ui/card';
import { Input } from './ui/input';
import { InlineProgress } from './ui/progress';
import { Tabs, TabsList, TabsTrigger } from './ui/tabs';
import { Tooltip, TooltipContent, TooltipTrigger } from './ui/tooltip';

interface BatchesViewProps {
  batches: Batch[];
  jobs: Job[];
  selectedJobId: string | null;
  onSelectJob: (jobId: string) => void;
  onOpenNewJob: (batchId?: string, source?: Job) => void;
  searchRequest: number;
  onSearchFocused: () => void;
  onRefresh: () => void;
}

export function BatchesView({
  batches,
  jobs,
  selectedJobId,
  onSelectJob,
  onOpenNewJob,
  searchRequest, onSearchFocused,
  onRefresh,
}: BatchesViewProps) {
  const { t, lang } = useI18n();
  const feedback = useFeedback();
  const { tab, setTab, search, setSearch, status, setStatus, totals, completedIds, filteredBatches, filtering, reset } =
    useBatchFilter(batches, jobs, t.status);
  const selection = useJobSelection(jobs, onRefresh);
  const searchInput = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (!searchRequest) return;
    searchInput.current?.select();
    onSearchFocused();
  }, [searchRequest, onSearchFocused]);
  const [collapsedBatches, setCollapsedBatches] = useState<Record<string, boolean>>({});
  const [archiving, setArchiving] = useState(false);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [compareBatchId, setCompareBatchId] = useState<string | null>(null);
  const [infoOpenBatches, setInfoOpenBatches] = useState<Record<string, boolean>>({});
  const [filteredCollapsed, setFilteredCollapsed] = useState<Record<string, boolean>>({});
  const toggleBatch = (id: string) => {
    const update = filtering ? setFilteredCollapsed : setCollapsedBatches;
    update((prev) => ({ ...prev, [id]: !prev[id] }));
  };

  const archiveCompleted = async () => {
    const count = completedIds.length;
    if (!count || archiving) return;
    const ok = await feedback.confirm({
      title: interpolate(t.batches.archiveAllConfirm, { count }),
      description: t.batches.archiveAllDescription,
      confirmLabel: t.batches.archive,
    });
    if (!ok) return;
    setArchiving(true);
    try {
      const result = await api.archiveCompleted(completedIds);
      feedback.success(interpolate(t.batches.archiveAllDone, {
        archived: result.count, skipped: count - result.count,
      }));
      onRefresh();
    } catch (err) {
      feedback.error(`${t.common.actionFailed}: ${errMessage(err)}`);
    } finally {
      setArchiving(false);
    }
  };

  const handleArchiveBatch = async (id: string) => {
    setBusyId(id);
    try {
      await api.archiveBatch(id);
      onRefresh();
    } catch (err) {
      feedback.error(`${t.common.actionFailed}: ${errMessage(err)}`);
    } finally {
      setBusyId(null);
    }
  };

  const handleUnarchiveBatch = async (id: string) => {
    setBusyId(id);
    try {
      await api.unarchiveBatch(id);
      onRefresh();
    } catch (err) {
      feedback.error(`${t.common.actionFailed}: ${errMessage(err)}`);
    } finally {
      setBusyId(null);
    }
  };
  const handleCancelJob = async (id: string, name?: string) => {
    const ok = await feedback.confirm({
      title: interpolate(t.common.cancelJobConfirm, { name: name ?? id }),
      confirmLabel: t.common.cancelJobAction,
      destructive: true,
    });
    if (!ok) return;
    setBusyId(id);
    try {
      await api.cancelJob(id);
      onRefresh();
    } catch (err) {
      feedback.error(`${t.common.actionFailed}: ${errMessage(err)}`);
    } finally {
      setBusyId(null);
    }
  };

  const handleRetryJob = async (id: string) => {
    setBusyId(id);
    try {
      await api.retryJob(id);
      onRefresh();
    } catch (err) {
      feedback.error(`${t.common.actionFailed}: ${errMessage(err)}`);
    } finally {
      setBusyId(null);
    }
  };

  const handleBumpPriority = async (job: Job) => {
    setBusyId(job.id);
    try {
      await api.setJobPriority(job.id, job.priority + 10);
      onRefresh();
    } catch (err) {
      feedback.error(`${t.common.actionFailed}: ${errMessage(err)}`);
    } finally {
      setBusyId(null);
    }
  };

  const activeCount = batches.filter((b) => !b.archived).length;
  const archivedCount = batches.filter((b) => b.archived).length;

  return (
    <div className="@container flex h-full min-h-0 flex-col gap-2.5">
      {/* Toolbar */}
      <div className="flex shrink-0 flex-wrap items-center justify-between gap-2.5">
        <Tabs value={tab} onValueChange={(v) => setTab(v as 'active' | 'archived')}>
          <TabsList>
            <TabsTrigger value="active">
              <span>{t.batches.active}</span>
              <span className="tabular-nums text-[10px] opacity-70">{activeCount}</span>
            </TabsTrigger>
            <TabsTrigger value="archived">
              <span>{t.batches.archived}</span>
              <span className="tabular-nums text-[10px] opacity-70">{archivedCount}</span>
            </TabsTrigger>
          </TabsList>
        </Tabs>

        <div className="relative order-last flex w-full items-center @min-[620px]:order-none @min-[620px]:ml-auto @min-[620px]:w-64">
          <Search className="pointer-events-none absolute left-2.5 h-3.5 w-3.5 text-[var(--text-muted)]" />
          <Input ref={searchInput} value={search} onChange={(e) => setSearch(e.target.value)}
            onKeyDown={(e) => { if (e.key === 'Escape') setSearch(''); }}
            aria-label={t.batches.filterPlaceholder} placeholder={t.batches.filterPlaceholder}
            className="bg-[var(--bg-surface)] pl-8 pr-16" />
          {search && <Button variant="ghost" size="icon-sm" className="absolute right-8"
            aria-label={t.batches.clearSearch} onClick={() => setSearch('')}>
            <X className="h-3.5 w-3.5" />
          </Button>}
          <div className="absolute right-0.5">
            <SavedFilters current={{ tab, status, search: search.trim() }}
              apply={(f) => { setTab(f.tab); setSearch(f.search); setStatus(f.status); }} />
          </div>
        </div>
        <div className="flex items-center gap-1">
          <SelectionToggle selection={selection} />
          <Button className="h-8 @max-[340px]:w-8 @max-[340px]:px-0" aria-label={t.batches.newJob} onClick={() => onOpenNewJob()}>
            <Plus className="h-3.5 w-3.5" />
            <span className="@max-[340px]:hidden">{t.batches.newJob}</span>
          </Button>
        </div>
      </div>

      {(totals.all > 0 || status !== 'all' || (tab === 'active' && activeCount > 0)) && (
        <div role="group" aria-label={t.batches.filterStatus}
          className="flex shrink-0 flex-wrap items-center gap-1">
          {(['all', ...statuses] as const).map((key) => {
            if (key !== 'all' && !totals[key] && status !== key) return null;
            return (
              <button type="button" key={key} aria-pressed={status === key}
                onClick={() => setStatus(key)}
                className="inline-flex cursor-pointer items-center gap-1.5 rounded-md px-2 py-1.5 text-xs text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] aria-pressed:bg-[var(--accent-soft)] aria-pressed:text-blue-700 dark:aria-pressed:text-blue-300">
                {key !== 'all' && <StatusDot status={key} />}
                {key === 'all' ? t.batches.allJobs : t.status[key]}
                <span className="text-[11px] font-medium tabular-nums">{totals[key]}</span>
              </button>
            );
          })}
          {tab === 'active' && !selection.ids && (
            <Button variant="outline" size="sm" className="ml-auto"
              disabled={completedIds.length === 0 || archiving || busyId !== null} onClick={archiveCompleted}>
              <Archive className="h-3.5 w-3.5" />
              {t.batches.archiveAll}
              <span className="tabular-nums text-[var(--text-muted)]">{completedIds.length}</span>
            </Button>
          )}
        </div>
      )}

      {selection.ids && <SelectionBar selection={selection} matches={filteredBatches.flatMap(b => b.visibleJobs)} />}

      {/* Scrollable Batch List */}
      <div className="min-h-0 flex-1 overflow-y-auto pr-1">
        {filteredBatches.length === 0 ? (
          <Card className="border-dashed px-6 py-12 text-center">
            <p className="text-sm font-medium text-[var(--text-secondary)]">
              {filtering ? t.batches.noMatches : interpolate(t.batches.emptyTitle, {
                tab: tab === 'active' ? t.batches.active : t.batches.archived,
              })}
            </p>
            {filtering ? (
              <Button size="sm" variant="outline" className="mt-3" onClick={reset}>{t.batches.reset}</Button>
            ) : <p className="mt-1 text-xs text-[var(--text-muted)]">{t.batches.emptyDesc}</p>}
          </Card>
        ) : (
          <div className="space-y-3 pb-2">
            {filteredBatches.map(({ batch, visibleJobs, counts, busy }) => {
              const collapsed = !!(filtering ? filteredCollapsed : collapsedBatches)[batch.id];
              return (
                <Card key={batch.id} className="overflow-hidden">
                  {/* Batch Header: Line 1 = title + right-aligned actions; Line 2 = status counts + tail-preserved path + time */}
                  <div className="space-y-1.5 border-b border-[var(--border-hairline)] bg-[var(--bg-subtle)]/50 px-3.5 py-2">
                    <div className="flex items-center justify-between gap-2">
                      {selection.ids && visibleJobs.length > 0 && (
                        <input type="checkbox" disabled={selection.working}
                          aria-label={interpolate(t.jobActions.selectBatch, { batch: batch.id })}
                          checked={visibleJobs.every(j => selection.ids?.has(j.id))}
                          ref={el => { if (el) el.indeterminate = visibleJobs.some(j => selection.ids?.has(j.id)) && !el.checked; }}
                          onChange={() => selection.toggle(visibleJobs)} />
                      )}
                      <button
                        type="button"
                        aria-expanded={!collapsed}
                        title={batch.id}
                        onClick={() => toggleBatch(batch.id)}
                        className="flex min-w-0 items-center gap-1.5 text-left cursor-pointer"
                      >
                        {collapsed ? (
                          <ChevronRight className="h-4 w-4 shrink-0 text-[var(--text-muted)]" />
                        ) : (
                          <ChevronDown className="h-4 w-4 shrink-0 text-[var(--text-muted)]" />
                        )}
                        <span className="truncate font-mono text-xs font-semibold text-[var(--text-primary)]">
                          {batch.id}
                        </span>
                      </button>

                      <div className="ml-auto flex shrink-0 items-center gap-1">
                        <Tooltip>
                          <TooltipTrigger asChild>
                            <Button
                              size="icon-sm"
                              aria-label={t.batches.infoTooltip}
                              variant="ghost"
                              onClick={() =>
                                setInfoOpenBatches((prev) => ({
                                  ...prev,
                                  [batch.id]: !prev[batch.id],
                                }))
                              }
                              className={
                                infoOpenBatches[batch.id]
                                  ? 'bg-[var(--bg-hover)] text-[var(--text-primary)]'
                                  : 'text-[var(--text-muted)] hover:text-[var(--text-primary)]'
                              }
                            >
                              <Info className="h-3.5 w-3.5" />
                            </Button>
                          </TooltipTrigger>
                          <TooltipContent>{t.batches.infoTooltip}</TooltipContent>
                        </Tooltip>
                        <Tooltip>
                          <TooltipTrigger asChild>
                            <Button
                              size="icon-sm"
                              aria-label={t.batches.compareTooltip}
                              variant="ghost"
                              onClick={() => setCompareBatchId(batch.id)}
                              className="text-[var(--text-muted)] hover:text-[var(--text-primary)]"
                            >
                              <BarChart3 className="h-3.5 w-3.5" />
                            </Button>
                          </TooltipTrigger>
                          <TooltipContent>{t.batches.compareTooltip}</TooltipContent>
                        </Tooltip>
                        <Tooltip>
                          <TooltipTrigger asChild>
                            <Button
                              size="sm"
                              variant="ghost"
                              className="h-7 px-2 text-xs"
                              onClick={() => onOpenNewJob(batch.id)}
                            >
                              {t.batches.addJob}
                            </Button>
                          </TooltipTrigger>
                          <TooltipContent>{t.batches.addJobTooltip}</TooltipContent>
                        </Tooltip>
                        {batch.archived ? (
                          <Tooltip>
                            <TooltipTrigger asChild>
                              <Button
                                size="icon-sm"
                                aria-label={t.batches.unarchiveTooltip}
                                variant="ghost"
                                disabled={busyId === batch.id}
                                onClick={() => handleUnarchiveBatch(batch.id)}
                                className="text-[var(--text-muted)] hover:text-[var(--text-primary)]"
                              >
                                <ArchiveRestore className="h-3.5 w-3.5" />
                              </Button>
                            </TooltipTrigger>
                            <TooltipContent>{t.batches.unarchiveTooltip}</TooltipContent>
                          </Tooltip>
                        ) : (
                          <Tooltip>
                            <TooltipTrigger asChild>
                              <span>
                                <Button
                                  size="icon-sm"
                                  aria-label={busy ? t.batches.archiveActiveTooltip : t.batches.archiveTooltip}
                                  variant="ghost"
                                  disabled={
                                    busyId === batch.id || busy
                                  }
                                  onClick={() => handleArchiveBatch(batch.id)}
                                  className="text-[var(--text-muted)] hover:text-[var(--text-primary)]"
                                >
                                  <Archive className="h-3.5 w-3.5" />
                                </Button>
                              </span>
                            </TooltipTrigger>
                            <TooltipContent>
                              {busy
                                ? t.batches.archiveActiveTooltip
                                : t.batches.archiveTooltip}
                            </TooltipContent>
                          </Tooltip>
                        )}
                      </div>
                    </div>

                    <div className="flex flex-wrap items-center justify-between gap-2 text-[10px]">
                      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px] font-medium tabular-nums text-[var(--text-secondary)]">
                        {statuses.map((key) => counts[key] > 0 && (
                          <span key={key} className="inline-flex items-center gap-1">
                            <StatusDot status={key} />{counts[key]} {t.status[key]}
                          </span>
                        ))}
                      </div>

                      <div className="flex min-w-0 items-center gap-2 text-[11px] text-[var(--text-muted)]">
                        {batch.project_dir && (() => {
                          const parts = batch.project_dir.split(/[\\/]/).filter(Boolean);
                          const shortPath = parts.length > 2 ? `…/${parts.slice(-2).join('/')}` : batch.project_dir;
                          return (
                            <span
                              title={batch.project_dir}
                              className="inline-flex max-w-[200px] items-center gap-1 truncate font-mono"
                            >
                              <FolderGit2 className="h-3 w-3 shrink-0" />
                              <span className="truncate">{shortPath}</span>
                            </span>
                          );
                        })()}
                        <span className="shrink-0 tabular-nums">
                          {formatRelativeTime(batch.created_at, lang)}
                        </span>
                      </div>
                    </div>
                  </div>

                  {/* Collapsible Batch Configuration Strip */}
                  {infoOpenBatches[batch.id] && (
                    <div className="tarmac-view-enter flex flex-wrap items-center gap-x-4 gap-y-1.5 border-b border-[var(--border-hairline)] bg-[var(--bg-canvas)] px-3.5 py-2 text-[11px] text-[var(--text-muted)]">
                      <span>
                        {t.batches.configOnFailure}:{' '}
                        <span className="font-mono text-[var(--text-primary)]">
                          {batch.on_failure || 'continue'}
                        </span>
                      </span>
                      <span>
                        {t.batches.configNotifyOn}:{' '}
                        <span className="font-mono text-[var(--text-primary)]">
                          {batch.notify_on || 'smart'}
                        </span>
                      </span>
                      {batch.notifier_ref && (
                        <span>
                          {t.batches.configNotifier}:{' '}
                          <span className="font-mono text-[var(--text-primary)]">
                            {batch.notifier_ref}
                          </span>
                        </span>
                      )}
                      <span>
                        {t.batches.configDebounce}:{' '}
                        <span className="font-mono text-[var(--text-primary)]">
                          {batch.notify_debounce_sec}s
                        </span>
                      </span>
                      {batch.project_dir && (
                        <span className="min-w-0 truncate">
                          {t.batches.configProjectDir}:{' '}
                          <span className="font-mono text-[var(--text-primary)]">
                            {batch.project_dir}
                          </span>
                        </span>
                      )}
                    </div>
                  )}

                  {/* Jobs List */}
                  {!collapsed && (
                    <div className="tarmac-view-enter divide-y divide-[var(--border-hairline)]">
                      {visibleJobs.length === 0 ? (
                        <div className="px-4 py-4 text-xs text-[var(--text-muted)]">
                          {t.batches.noJobs}
                        </div>
                      ) : (
                        visibleJobs.map((job) => {
                          const isSelected = selectedJobId === job.id;
                          const oom = job.status === 'failed' && isOOMOrSigkill(job);
                          const gpuCount = job.assigned_gpus?.length ?? 0;
                          return (
                            <div
                              key={job.id}

                              className={`group relative flex cursor-pointer items-center justify-between gap-2.5 px-3.5 py-2.5 transition-colors hover:bg-[var(--bg-hover)]/60 ${
                                isSelected ? 'bg-[var(--accent-soft)]' : ''
                              }`}
                            >
                              {selection.ids && (
                                <input type="checkbox" className="relative z-10 h-4 w-4 shrink-0 cursor-pointer"
                                  aria-label={interpolate(t.jobActions.selectJob, { job: job.name })}
                                  disabled={selection.working} checked={selection.ids.has(job.id)}
                                  onChange={() => selection.toggle([job])} />
                              )}
                              <div className="min-w-0 flex-1 space-y-1">
                                {/* Line 1: status + name + critical badges (left) | inline progress (right) */}
                                <div className="flex items-center justify-between gap-2">
                                  <div className="flex min-w-0 items-center gap-2">
                                    <JobStatusBadge status={job.status} />
                                    <button type="button" title={job.name} aria-current={isSelected || undefined}
                                      disabled={selection.working}
                                      aria-pressed={selection.ids?.has(job.id)}
                                      onClick={() => selection.ids ? selection.toggle([job]) : onSelectJob(job.id)}
                                      className="cursor-pointer truncate text-left text-xs font-semibold text-[var(--text-primary)] after:absolute after:inset-0 focus-visible:after:ring-2 focus-visible:after:ring-inset focus-visible:after:ring-[var(--accent)]">
                                      {job.name}
                                    </button>
                                    {oom && (
                                      <Badge variant="destructive" className="shrink-0 rounded px-1.5 py-0 text-[10px]">
                                        <AlertTriangle className="h-3 w-3" />
                                        {t.batches.oomBadge}
                                      </Badge>
                                    )}
                                    {job.attempt > 1 && (
                                      <Badge variant="warning" className="shrink-0 rounded px-1.5 py-0 font-mono text-[10px] tabular-nums">
                                        {interpolate(t.batches.retryCount, {
                                          n: job.attempt - 1,
                                          max: job.max_retries,
                                        })}
                                      </Badge>
                                    )}
                                    {job.priority !== 0 && (
                                      <Badge variant="default" className="shrink-0 rounded px-1.5 py-0 font-mono text-[10px] tabular-nums">
                                        P{job.priority}
                                      </Badge>
                                    )}
                                  </div>
                                  {!isTerminalStatus(job.status) && job.progress?.percent !== undefined && (
                                    <InlineProgress percent={job.progress.percent} className="shrink-0 @max-[420px]:[&>span:first-child]:hidden" />
                                  )}
                                </div>

                                {/* Line 2: node + duration + step/message or failure/command */}
                                <div className="flex min-w-0 items-center gap-x-3 text-[11px] text-[var(--text-muted)]">
                                  {job.assigned_node && (
                                    <span className="inline-flex max-w-[40%] shrink-0 items-center gap-1 font-mono">
                                      <Cpu className="h-3 w-3" />
                                      <span className="truncate">{job.assigned_node}</span>
                                      {gpuCount > 1 && ` ×${gpuCount}`}
                                    </span>
                                  )}
                                  <span className="shrink-0 tabular-nums">
                                    {formatDuration(job.started_at, job.finished_at)}
                                  </span>
                                  {job.status === 'queued' && job.queue_reasons?.length ? (
                                    <QueueReasons job={job} compact />
                                  ) : !isTerminalStatus(job.status) && (job.progress?.step !== undefined || job.progress?.message) ? (
                                    <span className="min-w-0 truncate font-mono text-[var(--text-secondary)]">
                                      {job.progress.step !== undefined ? `${t.batches.step} ${job.progress.step}` : ''}
                                      {job.progress.step !== undefined && job.progress.message ? ' · ' : ''}
                                      {job.progress.message ?? ''}
                                    </span>
                                  ) : job.status === 'failed' && job.failure_reason ? (
                                    <span className="min-w-0 truncate text-[var(--danger-text)]/90">
                                      {job.failure_reason}
                                    </span>
                                  ) : (
                                    <code className="min-w-0 truncate font-mono text-[var(--text-secondary)]">
                                      {job.command.join(' ')}
                                    </code>
                                  )}
                                </div>
                              </div>

                              {!selection.ids && <div
                                className="relative flex items-center gap-0.5 opacity-80 transition-opacity group-hover:opacity-100"
                              >
                                <Tooltip>
                                  <TooltipTrigger asChild>
                                    <Button size="icon-sm" variant="ghost" aria-label={t.jobActions.copy}
                                      onClick={() => onOpenNewJob('', job)}>
                                      <Copy className="h-3.5 w-3.5" />
                                    </Button>
                                  </TooltipTrigger>
                                  <TooltipContent>{t.jobActions.copy}</TooltipContent>
                                </Tooltip>
                                {job.status === 'queued' && (
                                  <Tooltip>
                                    <TooltipTrigger asChild>
                                      <Button
                                        size="icon-sm"
                                        aria-label={t.batches.priorityTooltip}
                                        variant="ghost"
                                        disabled={busyId === job.id}
                                        onClick={() => handleBumpPriority(job)}
                                      >
                                        <ArrowUp className="h-3.5 w-3.5" />
                                      </Button>
                                    </TooltipTrigger>
                                    <TooltipContent>{t.batches.priorityTooltip}</TooltipContent>
                                  </Tooltip>
                                )}
                                {!isTerminalStatus(job.status) && (
                                  <Tooltip>
                                    <TooltipTrigger asChild>
                                      <Button
                                        size="icon-sm"
                                        aria-label={t.batches.cancelTooltip}
                                        variant="ghost"
                                        disabled={busyId === job.id}
                                        onClick={() => handleCancelJob(job.id, job.name)}
                                        className="hover:text-[var(--danger-text)]"
                                      >
                                        <Square className="h-3.5 w-3.5" />
                                      </Button>
                                    </TooltipTrigger>
                                    <TooltipContent>{t.batches.cancelTooltip}</TooltipContent>
                                  </Tooltip>
                                )}
                                {isTerminalStatus(job.status) && (
                                  <Tooltip>
                                    <TooltipTrigger asChild>
                                      <Button
                                        size="icon-sm"
                                        aria-label={t.batches.retryTooltip}
                                        variant="ghost"
                                        disabled={busyId === job.id}
                                        onClick={() => handleRetryJob(job.id)}
                                      >
                                        <RotateCcw className="h-3.5 w-3.5" />
                                      </Button>
                                    </TooltipTrigger>
                                    <TooltipContent>{t.batches.retryTooltip}</TooltipContent>
                                  </Tooltip>
                                )}
                              </div>}
                            </div>
                          );
                        })
                      )}
                    </div>
                  )}
                </Card>
              );
            })}
          </div>
        )}
      </div>

      <BatchCompareModal
        batchId={compareBatchId}
        onClose={() => setCompareBatchId(null)}
        onSelectJob={onSelectJob}
      />
    </div>
  );
}
