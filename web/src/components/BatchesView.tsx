import { useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertTriangle,
  Archive,
  ArchiveRestore,
  ArrowUp,
  BarChart3,
  ChevronDown,
  ChevronRight,
  Copy,
  FolderGit2,
  Info,
  Plus,
  RotateCcw,
  Search,
  Trash2,
  X,
  Square,
} from 'lucide-react';
import { statuses, useBatchFilter } from '../hooks/useBatchFilter';
import { queueWarnings } from './analytics/queue';
import { api } from '../api';
import { interpolate, useI18n } from '../i18n';
import { JobActivity } from './JobActivity';
import type { Batch, Job, Node } from '../types';
import {
  canCancelJob,
  formatRelativeTime,
  progressPosition,
  isOOMOrSigkill,
  isTerminalStatus,
} from '../utils';
import { errMessage, useFeedback } from './ui/feedback';
import { SavedFilters } from './SavedFilters';
import { SelectionBar, SelectionToggle, useJobSelection } from './JobSelection';
import { BatchPurgeDialog } from './BatchPurgeDialog';
import { BatchCompareModal } from './BatchCompareModal';
import { JobStatusBadge, StatusDot } from './StatusBadge';
import { Badge } from './ui/badge';
import { Button } from './ui/button';
import { Card } from './ui/card';
import { Input } from './ui/input';
import { Tabs, TabsList, TabsTrigger } from './ui/tabs';
import { Hint, Tooltip, TooltipContent, TooltipTrigger } from './ui/tooltip';

interface BatchesViewProps {
  batches: Batch[];
  jobs: Job[];
  nodes: Node[];
  connected: boolean;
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
  nodes,
  connected,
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
  const [purgeTargets, setPurgeTargets] = useState<Batch[] | null>(null);
  const selectableJobs = useMemo(() => {
    const pending = new Set(batches.filter((b) => b.purge_pending).map((b) => b.id));
    return pending.size ? jobs.filter((job) => !pending.has(job.batch_id)) : jobs;
  }, [batches, jobs]);
  const selection = useJobSelection(selectableJobs, onRefresh);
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
  const archivedCount = batches.length - activeCount;
  const showArchive = tab === 'active' && !selection.ids && completedIds.length > 0;
  const showPurge = tab === 'archived' && !selection.ids && archivedCount > 0;
  const nodesById = new Map(nodes.map((node) => [node.id, node]));

  return (
    <div className="@container flex h-full min-h-0 flex-col gap-2.5">
      {/* Toolbar */}
      <div className="grid shrink-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-2.5 @min-[620px]:grid-cols-[auto_minmax(0,1fr)_auto]">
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

        <div className={`relative order-1 flex w-full items-center justify-self-end @min-[620px]:order-none @min-[620px]:max-w-64 ${showArchive || showPurge ? '' : '@max-[620px]:col-span-full'}`}>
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
        <div className="flex items-center justify-self-end gap-1">
          <SelectionToggle selection={selection} />
          <Button className="h-8 @max-[340px]:w-8 @max-[340px]:px-0" aria-label={t.batches.newJob} onClick={() => onOpenNewJob()}>
            <Plus className="h-3.5 w-3.5" />
            <span className="@max-[340px]:hidden">{t.batches.newJob}</span>
          </Button>
        </div>

        {(totals.all > 0 || status !== 'all' || (tab === 'active' && activeCount > 0) || showPurge) && (
          <div role="group" aria-label={t.batches.filterStatus}
            className={`order-2 col-span-full flex flex-wrap items-center gap-1 @max-[540px]:gap-0.5 ${showArchive || showPurge ? '@min-[620px]:col-span-2' : ''}`}>
            {(['all', ...statuses] as const).map((key) => {
              if (key !== 'all' && !totals[key] && status !== key) return null;
              return (
                <button type="button" key={key} aria-pressed={status === key}
                  onClick={() => setStatus(key)}
                  className="inline-flex cursor-pointer items-center gap-1.5 rounded-md px-2 py-1.5 text-xs text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] aria-pressed:bg-[var(--accent-soft)] aria-pressed:text-[var(--accent)] @max-[540px]:gap-1 @max-[540px]:px-1.5">
                  {key !== 'all' && <StatusDot status={key} />}
                  {key === 'all' ? t.batches.allJobs : t.status[key]}
                  <span className="text-[11px] font-medium tabular-nums">{totals[key]}</span>
                </button>
              );
            })}
          </div>
        )}
        {showPurge && (
          <Hint text={t.purge.manage}>
            <Button variant="outline" size="sm"
              className="order-1 justify-self-end hover:text-[var(--danger-text)] @max-[620px]:h-8 @max-[440px]:w-full @max-[440px]:px-2 @min-[620px]:order-2"
              aria-label={t.purge.manage} disabled={busyId !== null}
              onClick={() => setPurgeTargets(batches.filter((b) => b.archived))}>
              <Trash2 className="h-3.5 w-3.5" />
              <span className="@max-[440px]:hidden">{t.purge.manage}</span>
            </Button>
          </Hint>
        )}
        {showArchive && (
          <Button variant="outline" size="sm" className="order-1 justify-self-end @max-[620px]:h-8 @max-[440px]:w-full @max-[440px]:px-2 @min-[620px]:order-2"
            aria-label={`${t.batches.archiveAll} ${completedIds.length}`}
            disabled={archiving || busyId !== null} onClick={archiveCompleted}>
            <Archive className="h-3.5 w-3.5" />
            <span className="@max-[440px]:hidden">{t.batches.archiveAll}</span>
            <span className="hidden @min-[340px]:@max-[440px]:inline">{t.batches.archive}</span>
            <span className="tabular-nums text-[var(--text-muted)]">{completedIds.length}</span>
          </Button>
        )}
      </div>

      {selection.ids && <SelectionBar selection={selection} matches={filteredBatches.flatMap(b => b.batch.purge_pending ? [] : b.visibleJobs)} />}

      {/* Scrollable Batch List */}
      <div className="min-h-0 flex-1 overflow-y-auto">
        {filteredBatches.length === 0 ? (
          <Card className="border-dashed px-6 py-12 text-center">
            <p className="text-sm font-medium text-[var(--text-secondary)]">
              {filtering ? t.batches.noMatches : interpolate(t.batches.emptyTitle, {
                tab: tab === 'active' ? t.batches.active : t.batches.archived,
              })}
            </p>
            {filtering ? (
              <Button size="sm" variant="outline" className="mt-3" onClick={reset}>{t.batches.reset}</Button>
            ) : tab === 'active' && (
              <p className="mt-1 text-xs text-[var(--text-muted)]">{t.batches.emptyDesc}</p>
            )}
          </Card>
        ) : (
          <div className="space-y-3 pb-2">
            {filteredBatches.map(({ batch, visibleJobs, counts, busy }) => {
              const purgeLabel = batch.purge_pending ? t.purge.retry : t.purge.remove;
              const collapsed = !!(filtering ? filteredCollapsed : collapsedBatches)[batch.id];
              return (
                <Card key={batch.id} className="overflow-hidden">
                  <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2 gap-y-1 border-b border-[var(--border-hairline)] bg-[var(--bg-subtle)]/60 px-2.5 py-2 @min-[460px]:px-3.5 @min-[820px]:grid-cols-[auto_minmax(0,1fr)_auto] @min-[820px]:gap-x-4">
                    <div className="flex min-w-0 items-center gap-2 @min-[820px]:max-w-[32cqw]">
                      {!batch.purge_pending && selection.ids && visibleJobs.length > 0 && (
                        <input type="checkbox" disabled={selection.working}
                          aria-label={interpolate(t.jobActions.selectBatch, { batch: batch.id })}
                          checked={visibleJobs.every(j => selection.ids?.has(j.id))}
                          ref={el => { if (el) el.indeterminate = visibleJobs.some(j => selection.ids?.has(j.id)) && !el.checked; }}
                          onChange={() => selection.toggle(visibleJobs)} />
                      )}
                      <button
                        type="button"
                        aria-expanded={!collapsed}
                        onClick={() => toggleBatch(batch.id)}
                        className="flex min-h-7 min-w-0 cursor-pointer items-center gap-1.5 text-left"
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
                    </div>
                    <div className="flex items-center gap-0.5 @min-[460px]:gap-1 @min-[820px]:order-last">
                      <Tooltip>
                        <TooltipTrigger asChild>
                          <Button
                            size="icon-sm"
                            aria-label={t.batches.infoTooltip}
                            aria-expanded={!!infoOpenBatches[batch.id]}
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
                      {!batch.purge_pending && (
                        <Hint text={t.batches.addJobTooltip}>
                          <Button size="sm" variant="ghost" aria-label={t.batches.addJobTooltip}
                            className="h-7 px-2 text-xs @max-[460px]:w-7 @max-[460px]:px-0"
                            onClick={() => onOpenNewJob(batch.id)}>
                            <Plus className="h-3.5 w-3.5 @min-[460px]:hidden" />
                            <span className="@max-[460px]:hidden">{t.batches.addJob}</span>
                          </Button>
                        </Hint>
                      )}
                      {batch.archived ? (
                        <>
                          {!batch.purge_pending && (
                            <Hint text={t.batches.unarchiveTooltip}>
                              <Button size="icon-sm" aria-label={t.batches.unarchiveTooltip}
                                variant="ghost" disabled={busyId === batch.id}
                                onClick={() => handleUnarchiveBatch(batch.id)}
                                className="text-[var(--text-muted)] hover:text-[var(--text-primary)]">
                                <ArchiveRestore className="h-3.5 w-3.5" />
                              </Button>
                            </Hint>
                          )}
                          {!selection.ids && (
                            <Hint text={purgeLabel}>
                              <Button size="icon-sm" aria-label={purgeLabel} variant="ghost"
                                disabled={busy || busyId !== null} onClick={() => setPurgeTargets([batch])}
                                className="text-[var(--text-muted)] hover:text-[var(--danger-text)]">
                                {batch.purge_pending
                                  ? <RotateCcw className="h-3.5 w-3.5" />
                                  : <Trash2 className="h-3.5 w-3.5" />}
                              </Button>
                            </Hint>
                          )}
                        </>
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

                    <div className="col-span-2 flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 text-[11px] @min-[820px]:col-span-1">
                      {batch.purge_pending && (
                        <Hint text={batch.purge_error || t.purge.retryNotice}>
                          <Badge variant="warning" tabIndex={0}>{t.purge.pending}</Badge>
                        </Hint>
                      )}
                      {(collapsed || visibleJobs.length > 1) && statuses.map((key) => counts[key] > 0 && (
                        <span key={key} className="inline-flex items-center gap-1 font-medium tabular-nums text-[var(--text-secondary)]">
                          <StatusDot status={key} />{counts[key]} {t.status[key]}
                        </span>
                      ))}

                      <div className="flex min-w-0 items-center gap-2 text-[var(--text-muted)] @min-[820px]:ml-auto">
                        {batch.project_dir && (() => {
                          const parts = batch.project_dir.split(/[\\/]/).filter(Boolean);
                          const shortPath = parts.length > 2 ? `…/${parts.slice(-2).join('/')}` : batch.project_dir;
                          return (
                            <span
                              className="inline-flex max-w-[200px] items-center gap-1 truncate font-mono"
                            >
                              <FolderGit2 className="h-3 w-3 shrink-0" />
                              <span className="truncate">{shortPath}</span>
                            </span>
                          );
                        })()}
                        <span className="shrink-0 tabular-nums">
                          {batch.archived && batch.archived_at
                            ? interpolate(t.purge.archived, { time: formatRelativeTime(batch.archived_at, lang) })
                            : formatRelativeTime(batch.created_at, lang)}
                        </span>
                      </div>
                    </div>
                  </div>

                  {/* Collapsible Batch Configuration Strip */}
                  {infoOpenBatches[batch.id] && (
                    <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5 border-b border-[var(--border-hairline)] bg-[var(--bg-canvas)] px-3.5 py-2 text-[11px] text-[var(--text-muted)] [overflow-wrap:anywhere]">
                      {batch.purge_error && (
                        <span className="text-[var(--warning-text)]">{batch.purge_error}</span>
                      )}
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
                        <span className="min-w-0">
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
                    <div className="divide-y divide-[var(--border-hairline)]">
                      {visibleJobs.length === 0 ? (
                        <div className="px-4 py-4 text-xs text-[var(--text-muted)]">
                          {t.batches.noJobs}
                        </div>
                      ) : (
                        visibleJobs.map((job) => {
                          const isSelected = selectedJobId === job.id;
                          const oom = isOOMOrSigkill(job);
                          const node = job.assigned_node ? nodesById.get(job.assigned_node) : undefined;
                          const position = progressPosition(job.progress, t.batches);
                          const running = job.status === 'running';
                          const showProgress = running && (position !== undefined || job.progress?.percent !== undefined);
                          const [queueWarning] = queueWarnings(job, t.waiting);
                          return (
                            <div
                              key={job.id}
                              className={`group relative flex cursor-pointer items-center gap-2 px-2.5 py-1.5 transition-colors @min-[460px]:px-3 ${
                                isSelected ? 'bg-[var(--accent-soft)] shadow-[inset_3px_0_var(--accent)]' : 'hover:bg-[var(--bg-hover)]/60'
                              }`}
                            >
                              {!batch.purge_pending && selection.ids && (
                                <input type="checkbox" className="relative z-10 h-4 w-4 shrink-0 cursor-pointer"
                                  aria-label={interpolate(t.jobActions.selectJob, { job: job.name })}
                                  disabled={selection.working} checked={selection.ids.has(job.id)}
                                  onChange={() => selection.toggle([job])} />
                              )}
                              <div className="@container/runtime grid min-w-0 flex-1 grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2 gap-y-0.5">
                                {/* Keep whole groups together. In a narrow queue the live readings use the full row below the actions. */}
                                <div className={`flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 ${running ? '@max-[400px]/runtime:contents' : ''}`}>
                                  <div className="flex min-w-0 max-w-full items-center gap-2">
                                    <JobStatusBadge status={job.status} />
                                    <button type="button" aria-current={isSelected || undefined}
                                      disabled={selection.working}
                                      aria-pressed={!batch.purge_pending ? selection.ids?.has(job.id) : undefined}
                                      onClick={() => selection.ids && !batch.purge_pending ? selection.toggle([job]) : onSelectJob(job.id)}
                                      className="cursor-pointer truncate text-left text-xs font-semibold text-[var(--text-primary)] after:absolute after:inset-0 focus-visible:after:ring-2 focus-visible:after:ring-inset focus-visible:after:ring-[var(--accent)]">
                                      {job.name}
                                    </button>
                                    {oom && (
                                      <Badge variant="destructive" className="shrink-0 rounded px-1.5 py-0 text-[10px] @max-[420px]:px-1">
                                        <AlertTriangle className="h-3 w-3" />
                                        <span className="@max-[420px]:sr-only">{t.batches.oomBadge}</span>
                                      </Badge>
                                    )}
                                    {job.attempt > 1 && (
                                      <Badge variant="warning" className="shrink-0 rounded px-1.5 py-0 font-mono text-[10px] tabular-nums @max-[480px]:hidden">
                                        {interpolate(t.batches.retryCount, {
                                          n: job.attempt,
                                        })}
                                      </Badge>
                                    )}
                                    {job.priority !== 0 && (
                                      <Badge variant="default" className="shrink-0 rounded px-1.5 py-0 font-mono text-[10px] tabular-nums">
                                        P{job.priority}
                                      </Badge>
                                    )}
                                  </div>

                                  <div className="col-span-full flex min-w-0 max-w-full flex-auto items-center gap-1.5 text-[11px] text-[var(--text-muted)] empty:hidden">
                                    <JobActivity job={job} node={node} connected={connected} />
                                    {queueWarning ? (
                                      <span className="truncate text-[var(--warning-text)]">{queueWarning}</span>
                                    ) : job.status === 'collecting' && job.exit_code !== undefined ? (
                                      <span className="truncate">{t.jobDetail.exitCode} {job.exit_code}</span>
                                    ) : job.status === 'failed' && job.failure_reason ? (
                                      <span className="truncate text-[var(--danger-text)]/90">
                                        {oom ? `${t.jobDetail.exitCode} ${job.exit_code}` : job.failure_reason}
                                      </span>
                                    ) : running && !showProgress && job.progress?.message && (
                                      <span className="min-w-0 truncate @max-[440px]/runtime:hidden">{job.progress.message}</span>
                                    )}
                                    {showProgress && (
                                      <div className="ml-auto flex shrink-0 items-center gap-2 whitespace-nowrap tabular-nums text-[var(--text-secondary)]">
                                        {position !== undefined && <span>{position}</span>}
                                        {job.progress?.percent !== undefined && (
                                          <span className="min-w-[4ch] text-right text-xs font-semibold text-[var(--text-primary)]">
                                            {Number(job.progress.percent.toFixed(1))}%
                                          </span>
                                        )}
                                      </div>
                                    )}
                                  </div>
                                </div>
                                {!selection.ids && <div className="relative col-start-2 row-start-1 flex items-center justify-end gap-0.5 opacity-80 transition-opacity group-hover:opacity-100">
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
                                  {canCancelJob(job.status) && (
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
                                  {!batch.purge_pending && isTerminalStatus(job.status) && (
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

      {purgeTargets && (
        <BatchPurgeDialog batches={purgeTargets} jobs={jobs} onClose={() => setPurgeTargets(null)} onRefresh={onRefresh} />
      )}
      <BatchCompareModal
        batchId={batches.some((b) => b.id === compareBatchId) ? compareBatchId : null}
        onClose={() => setCompareBatchId(null)}
        onSelectJob={onSelectJob}
      />
    </div>
  );
}
