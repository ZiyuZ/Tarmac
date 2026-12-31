import { InfoTip } from '../ui/InfoTip';
import { useMemo, useState, type ReactNode } from 'react';
import { Archive, ChevronDown, ChevronRight, ExternalLink, File, Folder, Layers, Link2, Search, X } from 'lucide-react';
import { interpolate, useI18n } from '../../i18n';
import {
  formatStorage,
  storageIssue,
  storageJobs,
  storageProjectGroups,
  storageResources,
  storageSummary,
  type StorageAmount,
  type StorageFilter,
  type StorageSort,
} from '../../storage';
import type { StorageJob, StorageResource, StorageSnapshot } from '../../types';
import { JobStatusBadge } from '../StatusBadge';
import { Button } from '../ui/button';
import { Card } from '../ui/card';
import { Input } from '../ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../ui/select';
import { Hint } from '../ui/tooltip';

export type DetailsMode = 'outputs' | 'resources';
export type ResourceDetailsScope = StorageResource['scope'];

interface Props {
  mode: DetailsMode;
  resourceScope: ResourceDetailsScope;
  onResourceScopeChange: (scope: ResourceDetailsScope) => void;
  snapshot: StorageSnapshot;
  canExternal: boolean;
  onOpenJob?: (jobId: string) => void;
  onOpenResource?: (location: { scope: 'project' | 'shared'; parts: string[] }) => void;
}

export function StorageDetails({
  mode,
  resourceScope,
  onResourceScopeChange,
  snapshot,
  canExternal,
  onOpenJob,
  onOpenResource,
}: Props) {
  const { t } = useI18n();
  const s = t.storage;
  const [filter, setFilter] = useState<StorageFilter>('all');
  const [sort, setSort] = useState<StorageSort>('largest');
  const [search, setSearch] = useState('');

  const summary = useMemo(() => storageSummary(snapshot), [snapshot]);
  const jobs = useMemo(
    () => (mode === 'outputs' ? storageJobs(snapshot.jobs ?? [], filter, search, sort) : null),
    [snapshot, filter, search, sort, mode],
  );
  const projectGroups = useMemo(
    () => (mode === 'resources' && resourceScope === 'project' ? storageProjectGroups(snapshot.resources ?? [], search, sort) : []),
    [snapshot, mode, resourceScope, search, sort],
  );
  const flatResources = useMemo(
    () => (mode === 'resources' && resourceScope !== 'project' ? storageResources(snapshot.resources ?? [], resourceScope, search, sort) : []),
    [snapshot, mode, resourceScope, search, sort],
  );

  const query = search.trim();
  const placeholder = mode === 'outputs' ? s.search : s.searchFiles;
  const outputsBase = jobs ? jobs.totals[filter].bytes : 0;
  const projectBase = summary.sections.project.bytes;
  const flatBase = resourceScope === 'shared' ? summary.sections.shared.bytes : summary.sections.external.bytes;

  return (
    <div className="space-y-2.5">
      <div className="flex flex-wrap items-center gap-2">
        {mode === 'outputs' && jobs ? (
          <div role="group" aria-label={s.filter} className="mr-auto grid grid-cols-4 gap-1 @max-[810px]:w-full">
            {(['all', 'active', 'finished', 'archived'] as const).map((key) => (
              <button
                key={key}
                type="button"
                aria-pressed={filter === key}
                onClick={() => setFilter(key)}
                className="flex cursor-pointer flex-col items-center gap-0.5 rounded-md px-2 py-1.5 text-xs text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] aria-pressed:bg-[var(--accent-soft)] aria-pressed:text-[var(--accent)] @max-[410px]:px-0 @max-[410px]:text-[11px]"
              >
                <span>
                  {s[key]} <span className="text-[11px] tabular-nums opacity-70">{jobs.totals[key].count}</span>
                </span>
                <span className="text-[11px] font-medium tabular-nums @max-[410px]:text-[10px]">
                  {formatStorage(jobs.totals[key])}
                </span>
              </button>
            ))}
          </div>
        ) : (
          <div role="group" aria-label={s.resourcesGroup} className="mr-auto flex items-center gap-1 rounded-lg bg-[var(--bg-subtle)] p-0.5 @max-[810px]:w-full">
            {(['project', 'shared', 'external'] as const).map((key) => (
              <button
                key={key}
                type="button"
                aria-pressed={resourceScope === key}
                onClick={() => onResourceScopeChange(key)}
                className="flex-1 cursor-pointer rounded-md px-2.5 py-1 text-xs font-medium text-[var(--text-secondary)] transition-colors hover:text-[var(--text-primary)] aria-pressed:bg-[var(--bg-surface)] aria-pressed:text-[var(--text-primary)] aria-pressed:shadow-xs"
              >
                {s[key]}
              </button>
            ))}
          </div>
        )}

        <div className="relative min-w-0 flex-1 @min-[810px]:max-w-72">
          <Search className="pointer-events-none absolute left-2.5 top-2 size-4 text-[var(--text-muted)]" />
          <Input
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            aria-label={placeholder}
            placeholder={placeholder}
            className="bg-[var(--bg-surface)] px-8"
          />
          {search && (
            <Button
              size="icon-sm"
              variant="ghost"
              className="absolute right-0.5 top-0.5"
              aria-label={t.batches.clearSearch}
              onClick={() => setSearch('')}
            >
              <X className="size-3.5" />
            </Button>
          )}
        </div>

        <Select value={sort} onValueChange={(v) => setSort(v as StorageSort)}>
          <SelectTrigger className="w-auto bg-[var(--bg-surface)] px-2.5" aria-label={s.sort}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {(['largest', 'smallest', 'name'] as const).map((key) => (
              <SelectItem key={key} value={key}>{s[key]}</SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      {mode === 'resources' && resourceScope === 'external' && !snapshot.external_scanned ? (
        <Card className="px-4 py-8 text-center text-xs text-[var(--text-muted)]">
          {canExternal ? (
            <div className="flex items-center justify-center gap-1">
              {s.notScanned}
              <InfoTip label={s.externalOption} text={s.externalHint} />
            </div>
          ) : s.unsupported}
        </Card>
      ) : (
        <Card className="divide-y divide-[var(--border-hairline)] overflow-hidden text-xs">
          {mode === 'outputs' && jobs?.projects.map((project) => (
            <Group
              key={JSON.stringify([project.name, !!query])}
              amount={project}
              totalBytes={outputsBase}
              barColor="bg-blue-500/70"
              name={project.name || s.unnamed}
              meta={interpolate(s.count, { n: project.count })}
              initiallyOpen={!!query || jobs.projects.length === 1}
            >
              {project.batches.map((batch) => (
                <Group
                  key={batch.name}
                  amount={batch}
                  totalBytes={project.bytes}
                  barColor="bg-blue-500/55"
                  name={batch.name}
                  meta={interpolate(s.count, { n: batch.jobs.length })}
                  batch
                  archived={batch.archived}
                  initiallyOpen={!!query}
                >
                  {batch.jobs.map((job) => (
                    <JobRow
                      key={job.job_id}
                      job={job}
                      parentBytes={batch.bytes}
                      controller={!snapshot.node}
                      onOpenJob={onOpenJob}
                    />
                  ))}
                </Group>
              ))}
            </Group>
          ))}

          {mode === 'resources' && resourceScope === 'project' && projectGroups.map((group) => (
            <Group
              key={JSON.stringify(['res-proj', group.name, !!query])}
              amount={group}
              totalBytes={projectBase}
              barColor="bg-teal-500/70"
              name={group.name}
              meta={interpolate(s.itemCount, { n: group.items.length })}
              initiallyOpen={!!query || projectGroups.length <= 3}
              action={onOpenResource ? (
                <Hint text={s.openInBrowser}>
                  <Button
                    size="icon-sm"
                    variant="ghost"
                    aria-label={`${s.openInBrowser} ${group.name}`}
                    onClick={(e) => {
                      e.stopPropagation();
                      onOpenResource({ scope: 'project', parts: [group.name] });
                    }}
                  >
                    <ExternalLink className="size-3.5" />
                  </Button>
                </Hint>
              ) : undefined}
            >
              {group.items.map((item) => (
                <ResourceItemRow
                  key={`${item.project}/${item.name}`}
                  item={item}
                  parentBytes={group.bytes}
                  barColor="bg-teal-500/60"
                  indented
                  onOpenResource={onOpenResource}
                />
              ))}
            </Group>
          ))}

          {mode === 'resources' && resourceScope !== 'project' && flatResources.map((item) => (
            <ResourceItemRow
              key={`${item.scope}:${item.project}/${item.name}`}
              item={item}
              parentBytes={flatBase}
              barColor={resourceScope === 'shared' ? 'bg-violet-500/65' : 'bg-amber-500/70'}
              onOpenResource={onOpenResource}
            />
          ))}

          {mode === 'outputs' && !jobs?.projects.length && (
            <p className="p-8 text-center text-[var(--text-muted)]">{query || filter !== 'all' ? s.noMatches : s.noItems}</p>
          )}
          {mode === 'resources' && resourceScope === 'project' && !projectGroups.length && !snapshot.errors?.project && (
            <p className="p-8 text-center text-[var(--text-muted)]">{query ? s.noMatches : s.noItems}</p>
          )}
          {mode === 'resources' && resourceScope !== 'project' && !flatResources.length && !snapshot.errors?.[resourceScope] && (
            <p className="p-8 text-center text-[var(--text-muted)]">{query ? s.noMatches : s.noItems}</p>
          )}
        </Card>
      )}
    </div>
  );
}

function ProportionAmount({
  bytes,
  incomplete,
  totalBytes,
  barColor,
}: StorageAmount & { totalBytes: number; barColor: string }) {
  const ratio = totalBytes > 0 ? Math.max(0, Math.min(1, bytes / totalBytes)) : 0;
  const pct = ratio * 100;
  const pctLabel = totalBytes > 0 && bytes > 0 ? (pct < 0.1 ? '<0.1%' : `${pct.toFixed(pct >= 10 ? 0 : 1)}%`) : '';
  return (
    <div className="flex shrink-0 items-center gap-2.5">
      <div className="hidden w-20 flex-col items-end gap-0.5 @min-[550px]:flex">
        <div className="h-1.5 w-full overflow-hidden rounded-full bg-[var(--bg-subtle)]">
          <div className={`h-full rounded-full ${barColor}`} style={{ width: `${Math.max(bytes > 0 ? 2 : 0, pct)}%` }} />
        </div>
        {pctLabel && <span className="text-[10px] tabular-nums text-[var(--text-muted)]">{pctLabel}</span>}
      </div>
      <span className={`min-w-16 text-right font-medium tabular-nums ${incomplete ? 'text-[var(--warning-text)]' : ''}`}>
        {formatStorage({ bytes, incomplete })}
      </span>
    </div>
  );
}

function Group({
  name,
  meta,
  amount,
  totalBytes,
  barColor,
  batch,
  archived,
  initiallyOpen,
  action,
  children,
}: {
  name: string;
  meta: string;
  amount: StorageAmount;
  totalBytes: number;
  barColor: string;
  batch?: boolean;
  archived?: boolean;
  initiallyOpen: boolean;
  action?: ReactNode;
  children: ReactNode;
}) {
  const { t } = useI18n();
  const [open, setOpen] = useState(initiallyOpen);
  const Chevron = open ? ChevronDown : ChevronRight;
  const Icon = archived ? Archive : batch ? Layers : Folder;
  return (
    <div>
      <div className={`flex w-full items-center gap-1 pr-3 hover:bg-[var(--bg-hover)] ${batch ? 'pl-6 @min-[550px]:pl-9' : 'pl-3'}`}>
        <button
          type="button"
          aria-expanded={open}
          onClick={() => setOpen(!open)}
          className="flex min-w-0 flex-1 cursor-pointer items-center gap-2 py-2.5 text-left"
        >
          <Chevron className="size-3.5 shrink-0 text-[var(--text-muted)]" />
          <Icon className={`size-4 shrink-0 ${batch ? 'text-[var(--text-muted)]' : 'text-[var(--accent)]'}`} />
          <span className={`min-w-0 [overflow-wrap:anywhere] ${batch ? 'font-mono' : 'font-semibold'}`}>{name}</span>
          <span className="mr-auto shrink-0 text-[11px] text-[var(--text-muted)]">
            {archived && <span className="mr-2">{t.storage.archived}</span>}
            <span className="@max-[450px]:hidden">{meta}</span>
          </span>
        </button>
        {action}
        <ProportionAmount {...amount} totalBytes={totalBytes} barColor={barColor} />
      </div>
      {open && (
        <div className="divide-y divide-[var(--border-hairline)] border-t border-[var(--border-hairline)] bg-[var(--bg-subtle)]/30">
          {children}
        </div>
      )}
    </div>
  );
}

function ResourceItemRow({
  item,
  parentBytes,
  barColor,
  indented = false,
  onOpenResource,
}: {
  item: StorageResource;
  parentBytes: number;
  barColor: string;
  indented?: boolean;
  onOpenResource?: (location: { scope: 'project' | 'shared'; parts: string[] }) => void;
}) {
  const { t } = useI18n();
  const s = t.storage;
  const Icon = item.scope === 'external' ? Link2 : item.is_dir ? Folder : File;

  function openTarget() {
    if (!onOpenResource) return;
    if (item.scope === 'project') {
      const proj = item.project || item.name;
      onOpenResource({
        scope: 'project',
        parts: item.is_dir && item.name !== proj ? [proj, item.name] : [proj],
      });
      return;
    }
    if (item.scope === 'shared') {
      onOpenResource({ scope: 'shared', parts: item.is_dir ? [item.name] : [] });
      return;
    }
    onOpenResource(item.project ? { scope: 'project', parts: [item.project] } : { scope: 'shared', parts: [] });
  }

  return (
    <div className={`flex items-center justify-between gap-2 py-2.5 pr-3 hover:bg-[var(--bg-hover)]/50 ${indented ? 'pl-9 @min-[550px]:pl-12' : 'pl-3'}`}>
      <div className="flex min-w-0 flex-1 items-start gap-2">
        <Icon className={`mt-0.5 size-4 shrink-0 ${item.is_dir && item.scope !== 'external' ? 'text-[var(--accent)]' : 'text-[var(--text-muted)]'}`} />
        <div className="min-w-0 [overflow-wrap:anywhere]">
          {item.scope === 'external' && (
            <span className="mr-1.5 text-[var(--text-muted)]">{item.project || t.resources.shared} /</span>
          )}
          {onOpenResource ? (
            <button
              type="button"
              onClick={openTarget}
              className="cursor-pointer text-left font-medium hover:text-[var(--accent)] hover:underline"
            >
              {item.name}
            </button>
          ) : (
            <span className="font-medium">{item.name}</span>
          )}
          {item.error && <p className="mt-0.5 text-[11px] text-[var(--warning-text)]">{storageIssue(item.error, s)}</p>}
        </div>
      </div>
      <ProportionAmount bytes={item.bytes} incomplete={!!item.error} totalBytes={parentBytes} barColor={barColor} />
    </div>
  );
}

function JobRow({
  job,
  parentBytes,
  controller,
  onOpenJob,
}: {
  job: StorageJob;
  parentBytes: number;
  controller: boolean;
  onOpenJob?: (jobId: string) => void;
}) {
  const { t } = useI18n();
  const part = (bytes: number = 0) => formatStorage({ bytes, incomplete: !!job.error });
  return (
    <div className="flex items-center justify-between gap-2 py-2.5 pl-9 pr-3 @min-[550px]:pl-16">
      <div className="min-w-0 space-y-1 [overflow-wrap:anywhere]">
        <div className="flex flex-wrap items-center gap-1.5">
          <JobStatusBadge status={job.status} />
          {onOpenJob ? (
            <button
              type="button"
              onClick={() => onOpenJob(job.job_id)}
              className="cursor-pointer text-left font-medium text-[var(--accent)] hover:underline"
            >
              {job.name || job.job_id}
            </button>
          ) : (
            <span className="font-medium">{job.name || job.job_id}</span>
          )}
          {job.name && job.name !== job.job_id && (
            <span className="font-mono text-[10px] text-[var(--text-muted)]">{job.job_id}</span>
          )}
        </div>
        {controller && (
          <div className="flex flex-wrap gap-x-3 text-[11px] tabular-nums text-[var(--text-muted)]">
            <span>{t.storage.logs} {part(job.logs_bytes)}</span>
            <span>{t.storage.artifacts} {part(job.artifacts_bytes)}</span>
          </div>
        )}
        {job.error && <p className="text-[11px] text-[var(--warning-text)]">{job.error}</p>}
      </div>
      <ProportionAmount bytes={job.bytes} incomplete={!!job.error} totalBytes={parentBytes} barColor="bg-blue-500/50" />
    </div>
  );
}
