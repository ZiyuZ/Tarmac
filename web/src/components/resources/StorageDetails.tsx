import { useMemo, useState, type ReactNode } from 'react';
import { Archive, ChevronDown, ChevronRight, Folder, Layers, Search, X } from 'lucide-react';
import { interpolate, useI18n } from '../../i18n';
import {
  formatStorage, storageIssue, storageJobs, storageResources, type StorageAmount,
  type StorageFilter, type StorageSection, type StorageSort,
} from '../../storage';
import type { StorageJob, StorageSnapshot } from '../../types';
import { JobStatusBadge } from '../StatusBadge';
import { Button } from '../ui/button';
import { Card } from '../ui/card';
import { Input } from '../ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../ui/select';

export function StorageDetails({
  section,
  snapshot,
  onOpenJob,
}: {
  section: StorageSection;
  snapshot: StorageSnapshot;
  onOpenJob?: (jobId: string) => void;
}) {
  const { t } = useI18n();
  const s = t.storage;
  const [filter, setFilter] = useState<StorageFilter>('all');
  const [sort, setSort] = useState<StorageSort>('largest');
  const [search, setSearch] = useState('');
  const jobs = useMemo(() => section === 'jobs' ? storageJobs(snapshot.jobs ?? [], filter, search, sort) : null,
    [snapshot, filter, search, sort, section]);
  const resources = useMemo(() => section === 'jobs' ? [] : storageResources(snapshot.resources ?? [], section, search, sort),
    [snapshot, section, search, sort]);
  const query = search.trim();
  const placeholder = jobs ? s.search : s.searchFiles;
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        {jobs && (
          <div role="group" aria-label={s.filter} className="mr-auto grid grid-cols-4 gap-1 @max-[810px]:w-full">
            {(['all', 'active', 'finished', 'archived'] as const).map(key => (
              <button key={key} type="button" aria-pressed={filter === key} onClick={() => setFilter(key)}
                className="flex cursor-pointer flex-col items-center gap-0.5 rounded-md px-2 py-1.5 text-xs text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] aria-pressed:bg-[var(--accent-soft)] aria-pressed:text-[var(--accent)] @max-[410px]:px-0 @max-[410px]:text-[11px]">
                <span>{s[key]} <span className="text-[11px] tabular-nums opacity-70">{jobs.totals[key].count}</span></span>
                <span className="text-[11px] font-medium tabular-nums @max-[410px]:text-[10px]">
                  {formatStorage(jobs.totals[key])}
                </span>
              </button>
            ))}
          </div>
        )}
        <div className={`relative min-w-0 flex-1 @min-[810px]:max-w-72 ${jobs ? '' : 'mr-auto'}`}>
          <Search className="pointer-events-none absolute left-2.5 top-2 size-4 text-[var(--text-muted)]" />
          <Input value={search} onChange={e => setSearch(e.target.value)} aria-label={placeholder}
            placeholder={placeholder} className="bg-[var(--bg-surface)] px-8" />
          {search && (
            <Button size="icon-sm" variant="ghost" className="absolute right-0.5 top-0.5"
              aria-label={t.batches.clearSearch} onClick={() => setSearch('')}>
              <X className="size-3.5" />
            </Button>
          )}
        </div>
        <Select value={sort} onValueChange={v => setSort(v as StorageSort)}>
          <SelectTrigger className="w-auto bg-[var(--bg-surface)] px-2.5" aria-label={s.sort}><SelectValue /></SelectTrigger>
          <SelectContent>
            {(['largest', 'smallest', 'name'] as const).map(key => (
              <SelectItem key={key} value={key}>{s[key]}</SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <Card className="divide-y divide-[var(--border-hairline)] overflow-hidden text-xs">
        {jobs?.projects.map(project => (
          <Group key={JSON.stringify([project.name, !!query])} amount={project} name={project.name || s.unnamed}
            count={project.count} initiallyOpen={!!query}>
            {project.batches.map(batch => (
              <Group key={batch.name} amount={batch} name={batch.name} count={batch.jobs.length}
                batch archived={batch.archived} initiallyOpen={!!query}>
                {batch.jobs.map(job => (
                  <JobRow key={job.job_id} job={job} controller={!snapshot.node} onOpenJob={onOpenJob} />
                ))}
              </Group>
            ))}
          </Group>
        ))}
        {resources.map(item => (
          <div key={item.project + '/' + item.name} className="flex items-center justify-between gap-3 px-3 py-3">
            <div className="min-w-0 [overflow-wrap:anywhere]">
              {item.scope === 'external' && (
                <span className="mr-1.5 text-[var(--text-muted)]">{item.project || t.resources.shared} /</span>
              )}
              <span className="font-medium">{item.name}</span>
              {item.error && <p className="mt-1 text-[11px] text-[var(--warning-text)]">{storageIssue(item.error, s)}</p>}
            </div>
            <Amount bytes={item.bytes} incomplete={!!item.error} />
          </div>
        ))}
        {!jobs?.projects.length && !resources.length && !(section !== 'jobs' && snapshot.errors?.[section]) && (
          <p className="p-8 text-center text-[var(--text-muted)]">{query || filter !== 'all' ? s.noMatches : s.noItems}</p>
        )}
      </Card>
    </>
  );
}

function Amount(amount: StorageAmount) {
  return (
    <span className={`shrink-0 font-medium tabular-nums ${amount.incomplete ? 'text-[var(--warning-text)]' : ''}`}>
      {formatStorage(amount)}
    </span>
  );
}

function Group({ name, count, amount, batch, archived, initiallyOpen, children }: {
  name: string;
  count: number;
  amount: StorageAmount;
  batch?: boolean;
  archived?: boolean;
  initiallyOpen: boolean;
  children: ReactNode;
}) {
  const { t } = useI18n();
  const [open, setOpen] = useState(initiallyOpen);
  const Chevron = open ? ChevronDown : ChevronRight;
  const Icon = archived ? Archive : batch ? Layers : Folder;
  return (
    <div>
      <button type="button" aria-expanded={open} onClick={() => setOpen(!open)}
        className={`flex w-full cursor-pointer items-center gap-2 py-3 pr-3 text-left hover:bg-[var(--bg-hover)] ${batch ? 'pl-6 @min-[550px]:pl-9' : 'pl-3'}`}>
        <Chevron className="size-3.5 shrink-0 text-[var(--text-muted)]" />
        <Icon className={`size-4 shrink-0 ${batch ? 'text-[var(--text-muted)]' : 'text-[var(--accent)]'}`} />
        <span className={`min-w-0 [overflow-wrap:anywhere] ${batch ? 'font-mono' : 'font-semibold'}`}>{name}</span>
        <span className="mr-auto shrink-0 text-[11px] text-[var(--text-muted)]">
          {archived && <span className="mr-2">{t.storage.archived}</span>}
          <span className="@max-[450px]:hidden">{interpolate(t.storage.count, { n: count })}</span>
        </span>
        <Amount {...amount} />
      </button>
      {open && <div className="divide-y divide-[var(--border-hairline)] border-t border-[var(--border-hairline)] bg-[var(--bg-subtle)]/30">{children}</div>}
    </div>
  );
}

function JobRow({
  job,
  controller,
  onOpenJob,
}: {
  job: StorageJob;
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
          {job.name && job.name !== job.job_id && <span className="font-mono text-[10px] text-[var(--text-muted)]">{job.job_id}</span>}
        </div>
        {controller && (
          <div className="flex flex-wrap gap-x-3 text-[11px] tabular-nums text-[var(--text-muted)]">
            <span>{t.storage.logs} {part(job.logs_bytes)}</span>
            <span>{t.storage.artifacts} {part(job.artifacts_bytes)}</span>
          </div>
        )}
        {job.error && <p className="text-[11px] text-[var(--warning-text)]">{job.error}</p>}
      </div>
      <Amount bytes={job.bytes} incomplete={!!job.error} />
    </div>
  );
}
