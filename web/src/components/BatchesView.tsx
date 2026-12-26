import { EmptyState } from './ui/EmptyState';
import type { RowActions } from '../hooks/useRowActions';
import { useEffect, useMemo, useRef, useState } from 'react';
import {
  Archive,
  BarChart3,
  ChevronDown,
  ChevronRight,
  FolderGit2,
  Plus,
  RotateCcw,
  Search,
  Trash2,
  X,
} from 'lucide-react';
import { statuses, useBatchFilter } from '../hooks/useBatchFilter';
import { batchQueueActions } from './analytics/queue';
import { api } from '../api';
import { interpolate, useI18n } from '../i18n';
import { ArchivedJobs } from './ArchivedJobs';
import { ErrorState } from './ui/ErrorState';
import { LoadMore } from './ui/LoadMore';
import { LoadingState } from './ui/loading-state';
import { BatchJobRow } from './BatchJobRow';
import { BatchConfigDialog } from './BatchConfigDialog';
import { QueueMenu } from './QueueMenu';
import { TemporaryBadge } from './TemporaryBadge';
import type { ArchiveEntry, Batch, Job, Node, Notifier } from '../types';
import { formatRelativeTime } from '../utils';
import { errMessage, useFeedback } from './ui/feedback';
import { SavedFilters } from './SavedFilters';
import { SelectionBar, SelectionToggle, useJobSelection } from './JobSelection';
import { BatchCancelDialog } from './BatchCancelDialog';
import { BatchPurgeDialog } from './BatchPurgeDialog';
import { BatchCompareModal } from './BatchCompareModal';
import { PriorityBadge, StatusDot } from './StatusBadge';
import { Badge } from './ui/badge';
import { Button } from './ui/button';
import { Card } from './ui/card';
import { Input } from './ui/input';
import { Tabs, TabsList, TabsTrigger } from './ui/tabs';
import { Hint } from './ui/tooltip';

interface BatchesViewProps {
  actions: RowActions;
  batches: Batch[];
  jobs: Job[];
  nodes: Node[];
  notifiers: Notifier[];
  connected: boolean;
  selectedJobId: string | null;
  archivedBatchId?: string;
  focusBatch?: { id: string; archived?: boolean; seq: number } | null;
  onSelectJob: (jobId: string) => void;
  onOpenNewJob: (batchId?: string, source?: Job) => void;
  searchRequest: number;
  onSearchFocused: () => void;
  onRefresh: () => void;
}

export function BatchesView({
  actions,
  batches,
  jobs,
  nodes,
  notifiers,
  connected,
  selectedJobId,
  focusBatch,
  archivedBatchId,
  onSelectJob,
  onOpenNewJob,
  searchRequest, onSearchFocused,
  onRefresh,
}: BatchesViewProps) {
  const { t, lang } = useI18n();
  const feedback = useFeedback();
  const {
    archive, archiveQuery, archiveRevision, summaries, tab, setTab, search, setSearch, status, setStatus, totals, completedIds,
    filteredBatches, positions, firstByBatch, filtering, reset,
  } = useBatchFilter(batches, jobs, t.status);
  const [cancelTarget, setCancelTarget] = useState<{ batch: Batch; cancellable: number; runningOrCollecting: number } | null>(null);
  const [purgeTargets, setPurgeTargets] = useState<Batch[] | null>(null);
  const selection = useJobSelection(jobs, batches, onRefresh, tab === 'archived', archiveQuery, archiveRevision);
  const selectionGroups = useMemo(() => {
    const groups = new Map<string, ArchiveEntry[]>();
    if (tab === 'archived' && selection.ids && !selection.entries.error) {
      for (const row of selection.entries.rows) {
        if (!row.match || (status !== 'all' && row.status !== status)) continue;
        const group = groups.get(row.batch_id);
        if (group) group.push(row);
        else groups.set(row.batch_id, [row]);
      }
    }
    return groups;
  }, [tab, !!selection.ids, selection.entries.rows, selection.entries.error, status]);
  const selectionFor = (batch: Batch, visibleJobs: Job[]): ArchiveEntry[] =>
    batch.archived ? selectionGroups.get(batch.id) ?? [] : visibleJobs;
  const searchInput = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (!searchRequest) return;
    searchInput.current?.select();
    onSearchFocused();
  }, [searchRequest, onSearchFocused]);
  useEffect(() => {
    if (!focusBatch) return;
    setTab(focusBatch.archived ? 'archived' : 'active');
    setSearch(focusBatch.id);
    setStatus('all');
    setFilteredCollapsed((prev) => ({ ...prev, [focusBatch.id]: false }));
  }, [focusBatch, setTab, setSearch, setStatus]);
  const [collapsedBatches, setCollapsedBatches] = useState<Record<string, boolean>>({});
  const [archiving, setArchiving] = useState(false);
  const [compareBatchId, setCompareBatchId] = useState<string | null>(null);
  const [configId, setConfigId] = useState<string | null>(null);
  const configBatch = batches.find((batch) => batch.id === configId);
  const [filteredCollapsed, setFilteredCollapsed] = useState<Record<string, boolean>>({});
  const [limit, setLimit] = useState(16);
  useEffect(() => { setLimit(16); }, [tab, search, status]);
  useEffect(() => {
    if (!archivedBatchId || tab === 'archived') return;
    setTab('archived');
    setSearch(archivedBatchId);
    setStatus('all');
    setFilteredCollapsed(prev => ({ ...prev, [archivedBatchId]: false }));
  }, [archivedBatchId]);
  const shown = tab === 'archived' ? filteredBatches.slice(0, limit) : filteredBatches;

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

  const activeCount = batches.filter((b) => !b.archived).length;
  const archivedCount = batches.length - activeCount;
  const showArchive = tab === 'active' && !selection.ids && completedIds.length > 0;
  const showPurge = tab === 'archived' && !selection.ids && archivedCount > 0;
  const nodesById = new Map(nodes.map((node) => [node.id, node]));

  return (
    <div className="@container flex h-full min-h-0 flex-col gap-2.5">
      {/* Toolbar */}
      <div className="grid shrink-0 grid-cols-[minmax(0,1fr)_auto] items-center gap-2.5 @min-[620px]:grid-cols-[auto_minmax(0,1fr)_auto]">
        <Tabs value={tab} onValueChange={(v) => { if (v === 'active' || v === 'archived') setTab(v); }}>
          <TabsList className="max-w-full pointer-coarse:h-9 @max-[400px]:[&>button]:gap-1 @max-[400px]:[&>button]:px-1.5">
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

        <div className={`relative order-1 flex w-full items-center justify-self-end @min-[620px]:order-none @min-[620px]:max-w-64 ${showArchive ? '' : '@max-[620px]:col-span-full'}`}>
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
          {tab === 'active' && (
            <Button className="h-8 pointer-coarse:h-9 @max-[365px]:w-9 @max-[365px]:px-0" aria-label={t.batches.newJob} onClick={() => onOpenNewJob()}>
              <Plus className="h-3.5 w-3.5" />
              <span className="@max-[365px]:hidden">{t.batches.newJob}</span>
            </Button>
          )}
          {showPurge && (
            <Hint text={t.purge.manage}>
              <Button variant="outline" size="sm"
                className="h-8 pointer-coarse:h-9 hover:text-[var(--danger-text)] @max-[365px]:w-9 @max-[365px]:px-0"
                aria-label={t.purge.manage} disabled={actions.busy.size > 0}
                onClick={() => setPurgeTargets(batches.filter((b) => b.archived))}>
                <Trash2 className="h-3.5 w-3.5" />
                <span className="@max-[365px]:hidden">{t.purge.manage}</span>
              </Button>
            </Hint>
          )}
        </div>

        {(totals.all > 0 || status !== 'all' || (tab === 'active' && activeCount > 0)) && (
          <div role="group" aria-label={t.batches.filterStatus}
            className={`order-2 col-span-full flex flex-wrap items-center gap-1 @max-[540px]:flex-nowrap @max-[540px]:overflow-x-auto @max-[540px]:gap-0.5 ${showArchive ? '@min-[620px]:col-span-2' : ''}`}>
            {(['all', ...statuses] as const).map((key) => {
              if (key !== 'all' && !totals[key] && status !== key) return null;
              return (
                <button type="button" key={key} aria-pressed={status === key}
                  onClick={() => setStatus(key)}
                  className="inline-flex shrink-0 cursor-pointer items-center gap-1.5 rounded-md pointer-coarse:min-h-9 px-2 py-1.5 text-xs text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] aria-pressed:bg-[var(--accent-soft)] aria-pressed:text-[var(--accent)] @max-[540px]:gap-1 @max-[540px]:px-1.5">
                  {key !== 'all' && <StatusDot status={key} />}
                  {key === 'all' ? t.batches.allJobs : t.status[key]}
                  <span className="text-[11px] font-medium tabular-nums">{totals[key]}</span>
                </button>
              );
            })}
          </div>
        )}
        {showArchive && (
          <Button variant="outline" size="sm" className="order-1 justify-self-end @max-[620px]:h-8 @max-[440px]:w-full @max-[440px]:px-2 @min-[620px]:order-2"
            aria-label={`${t.batches.archiveAll} ${completedIds.length}`}
            disabled={archiving || actions.busy.size > 0} onClick={archiveCompleted}>
            <Archive className="h-3.5 w-3.5" />
            <span className="@max-[440px]:hidden">{t.batches.archiveAll}</span>
            <span className="hidden @min-[340px]:@max-[440px]:inline">{t.batches.archive}</span>
            <span className="tabular-nums text-[var(--text-muted)]">{completedIds.length}</span>
          </Button>
        )}
      </div>

      {selection.entries.error && <ErrorState message={selection.entries.error} retry={selection.entries.reload} />}
      {selection.ids && <SelectionBar selection={selection} matches={archive.loading || archive.error ? [] :
        filteredBatches.flatMap(b => b.batch.purge_pending ? [] : selectionFor(b.batch, b.visibleJobs))} />}

      {/* Scrollable Batch List */}
      <div key={tab} className="min-h-0 flex-1 overflow-y-auto">
        {archive.error ? <ErrorState message={archive.error} retry={archive.reload} />
          : archive.loading ? <LoadingState />
          : filteredBatches.length === 0 ? (
          <EmptyState
            title={filtering ? t.batches.noMatches : interpolate(t.batches.emptyTitle, {
              tab: tab === 'active' ? t.batches.active : t.batches.archived,
            })}
            description={!filtering && tab === 'active' ? t.batches.emptyDesc : undefined}
          >
            {filtering && <Button size="sm" variant="outline" onClick={reset}>{t.batches.reset}</Button>}
          </EmptyState>
        ) : (
          <div className="space-y-3 pb-2">
            {shown.map(({ batch, visibleJobs, counts, busy, hasJobs, cancellable, runningOrCollecting }) => {
              const collapsed = (filtering ? filteredCollapsed : collapsedBatches)[batch.id] ?? !!batch.archived;
              const selectable = selectionFor(batch, visibleJobs);
              const pageQuery = batch.archived && !collapsed
                ? archiveQuery + '&' + new URLSearchParams({ batch_id: batch.id, status: status === 'all' ? '' : status })
                : '';
              const first = firstByBatch.get(batch.id);
              const { canAppend, canSchedule, canMove, canArchive } = batchQueueActions(batch, busy, firstByBatch);
              const purgeLabel = batch.purge_pending ? t.purge.retry : t.purge.remove;
              const toggle = filtering ? setFilteredCollapsed : setCollapsedBatches;
              const render = (job: Job) => {
                const position = positions.get(job.id);
                return (
                  <BatchJobRow
                    key={job.id} job={job} batch={batch}
                    node={job.assigned_node ? nodesById.get(job.assigned_node) : undefined}
                    position={position} canMove={position !== undefined && positions.size > 1}
                    canMoveWithinBatch={firstByBatch.size > 1 && position !== first}
                    connected={connected} isSelected={selectedJobId === job.id}
                    selection={selection} actions={actions}
                    onSelectJob={onSelectJob} onOpenNewJob={onOpenNewJob}
                  />
                );
              };
              return (
                <Card key={batch.id} className="overflow-hidden">
                  <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2 gap-y-1 border-b border-[var(--border-hairline)] bg-[var(--bg-subtle)]/60 px-2.5 py-2 @min-[460px]:px-3.5 @min-[820px]:grid-cols-[auto_minmax(0,1fr)_auto] @min-[820px]:gap-x-4">
                    <div className="flex min-w-0 items-center gap-2 @min-[820px]:max-w-[32cqw]">
                      {!batch.purge_pending && selection.ids && selectable.length > 0 && (
                        <input type="checkbox" disabled={selection.working}
                          aria-label={interpolate(t.jobActions.selectBatch, { batch: batch.id })}
                          checked={selectable.every(j => selection.ids?.has(j.id))}
                          ref={el => { if (el) el.indeterminate = selectable.some(j => selection.ids?.has(j.id)) && !el.checked; }}
                          onChange={() => selection.toggle(selectable)} />
                      )}
                      <button
                        type="button"
                        aria-expanded={!collapsed}
                        onClick={() => toggle(prev => ({ ...prev, [batch.id]: !collapsed }))}
                        className="flex min-h-7 min-w-0 cursor-pointer items-center gap-1.5 text-left pointer-coarse:min-h-10"
                      >
                        {collapsed ? (
                          <ChevronRight className="h-4 w-4 shrink-0 text-[var(--text-muted)]" />
                        ) : (
                          <ChevronDown className="h-4 w-4 shrink-0 text-[var(--text-muted)]" />
                        )}
                        <span title={batch.id} className="line-clamp-2 break-all font-mono text-xs font-semibold text-[var(--text-primary)] @min-[540px]:line-clamp-1">
                          {batch.id}
                        </span>
                      </button>
                      {batch.paused && !batch.archived && (
                        <Badge variant="muted" className="shrink-0 px-1.5 py-0 text-[10px]">
                          {t.status.paused}
                        </Badge>
                      )}
                      {!!batch.priority && !batch.archived && (
                        <PriorityBadge priority={batch.priority} />
                      )}
                    </div>
                    <div className="flex items-center gap-0.5 @min-[460px]:gap-1 @min-[820px]:order-last">
                      <Hint text={t.batches.compareTooltip}>
                        <Button
                          size="icon-sm"
                          aria-label={t.batches.compareTooltip}
                          variant="ghost"
                          onClick={() => setCompareBatchId(batch.id)}
                          className={`${selection.ids ? "" : "max-sm:hidden"} text-[var(--text-muted)] hover:text-[var(--text-primary)]`}
                        >
                          <BarChart3 className="h-3.5 w-3.5" />
                        </Button>
                      </Hint>
                      {canAppend && (
                        <Hint text={t.batches.addJobTooltip}>
                          <Button size="sm" variant="ghost" aria-label={t.batches.addJobTooltip}
                            className="h-7 px-2 text-xs pointer-coarse:min-h-10 pointer-coarse:min-w-10 @max-[460px]:w-7 @max-[460px]:px-0"
                            onClick={() => onOpenNewJob(batch.id)}>
                            <Plus className="h-3.5 w-3.5 @min-[460px]:hidden" />
                            <span className="@max-[460px]:hidden">{t.batches.addJob}</span>
                          </Button>
                        </Hint>
                      )}
                      {batch.purge_pending && !selection.ids && (
                        <Hint text={purgeLabel}>
                          <Button size="icon-sm" aria-label={purgeLabel} variant="ghost"
                            disabled={busy || actions.busy.size > 0} onClick={() => setPurgeTargets([batch])}
                            className="text-[var(--danger-text)]">
                            <RotateCcw className="h-3.5 w-3.5" />
                          </Button>
                        </Hint>
                      )}
                      {!selection.ids && (
                        <QueueMenu
                          target="batch"
                          onCompare={() => setCompareBatchId(batch.id)}
                          paused={!!batch.paused}
                          disabled={actions.busy.size > 0}
                          canSchedule={canSchedule}
                          onConfig={() => setConfigId(batch.id)}
                          onCopyName={() => feedback.copy(batch.id, t.batches.copyName)}
                          onTogglePause={
                            canSchedule
                              ? () => actions.run(batch.id, () => api.setBatchPaused(batch.id, !batch.paused))
                              : undefined
                          }
                          onMove={
                            canSchedule && canMove
                              ? (action) => actions.run(batch.id, () => api.reorderBatch(batch.id, action))
                              : undefined
                          }
                          onArchive={
                            canArchive
                              ? () => actions.run(batch.id, () => api.archiveBatch(batch.id))
                              : undefined
                          }
                          onUnarchive={
                            batch.archived && !batch.purge_pending
                              ? () => actions.run(batch.id, () => api.unarchiveBatch(batch.id))
                              : undefined
                          }
                          onCancelBatch={
                            !batch.archived && !batch.purge_pending && cancellable > 0
                              ? () => setCancelTarget({ batch, cancellable, runningOrCollecting })
                              : undefined
                          }
                          onPurge={
                            hasJobs && !busy
                              ? () => setPurgeTargets([batch])
                              : undefined
                          }
                          purgePending={batch.purge_pending}
                          purgeLabel={purgeLabel}
                        />
                      )}
                    </div>

                    <div className="col-span-2 flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 text-[11px] @min-[820px]:col-span-1">
                      {!!batch.ttl_sec && (collapsed || !counts.running) && <TemporaryBadge batch={batch} />}
                      {batch.purge_pending && (
                        <Hint text={batch.purge_error || t.purge.retryNotice}>
                          <Badge variant="warning" tabIndex={0}>{t.purge.pending}</Badge>
                        </Hint>
                      )}
                      {(collapsed || counts.all > 1) && statuses.map((key) => counts[key] > 0 && (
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

                  {/* Jobs List */}
                  {!collapsed && (
                    <div className="divide-y divide-[var(--border-hairline)]">
                      {counts.all === 0 ? (
                        <div className="px-4 py-4 text-xs text-[var(--text-muted)]">
                          {t.batches.noJobs}
                        </div>
                      ) : (
                        batch.archived
                          ? <ArchivedJobs key={pageQuery} query={pageQuery} total={counts.all} render={render} />
                          : visibleJobs.map(render)
                      )}
                    </div>
                  )}
                </Card>
              );
            })}
            {shown.length < filteredBatches.length && (
              <LoadMore label={t.batches.loadMoreBatches} load={() => setLimit(limit + 16)} />
            )}
          </div>
        )}
      </div>

      {configBatch && (
        <BatchConfigDialog key={configBatch.id} batch={configBatch} notifiers={notifiers}
          onClose={() => setConfigId(null)} onRefresh={onRefresh} />
      )}
      {cancelTarget && (
        <BatchCancelDialog
          batch={cancelTarget.batch}
          cancellable={cancelTarget.cancellable}
          runningOrCollecting={cancelTarget.runningOrCollecting}
          onClose={() => setCancelTarget(null)}
          onRefresh={onRefresh}
        />
      )}
      {purgeTargets && (
        <BatchPurgeDialog batches={purgeTargets} jobs={jobs} archiveSummaries={summaries} onClose={() => setPurgeTargets(null)} onRefresh={onRefresh} />
      )}
      <BatchCompareModal
        batchId={batches.some((b) => b.id === compareBatchId) ? compareBatchId : null}
        onClose={() => setCompareBatchId(null)}
        onSelectJob={onSelectJob}
      />
    </div>
  );
}
