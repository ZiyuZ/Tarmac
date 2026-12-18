import { useRef, useState } from 'react';
import { canEditJob } from '../../jobConfig';
import { targetNode } from '../analytics/queue';
import { CommandBlock } from './CommandBlock';
import { EditJobDialog } from './EditJobDialog';
import { JobHistoryDialog } from './JobHistoryDialog';
import { Hint } from '../ui/tooltip';
import { History, Pencil, Terminal } from 'lucide-react';
import { useI18n } from '../../i18n';
import type { Job, Node } from '../../types';
import { formatTimestamp } from '../../utils';
import { Badge } from '../ui/badge';
import { Button } from '../ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '../ui/popover';

export function RunDetails({ job, nodes, selectedRevision, onRefresh, purgePending }: {
  job: Job;
  nodes: Node[];
  selectedRevision?: number;
  purgePending?: boolean;
  onRefresh: () => void;
}) {
  const { t } = useI18n();
  const heading = useRef<HTMLHeadingElement>(null);
  const [open, setOpen] = useState(false);
  const [dialog, setDialog] = useState<'edit' | 'history'>();
  function show(value: 'edit' | 'history') {
    setOpen(false);
    setDialog(value);
  }
  return (
    <>
      <Popover open={open} onOpenChange={setOpen}>
        <Hint text={t.jobDetail.viewFullCommand}>
          <PopoverTrigger asChild>
            <Button
              size="sm"
              variant="ghost"
              aria-label={t.metrics.details}
              className="px-1.5 @max-[520px]:w-7"
            >
              <Terminal className="size-3.5" />
              <span className="@max-[520px]:hidden">{t.metrics.details}</span>
            </Button>
          </PopoverTrigger>
        </Hint>
        <PopoverContent aria-label={t.metrics.details} className="w-[30rem] space-y-3 text-xs"
          onOpenAutoFocus={event => { event.preventDefault(); heading.current?.focus(); }}>
          <div>
            <h3 ref={heading} tabIndex={-1} className="font-semibold outline-none [overflow-wrap:anywhere]">{job.name}</h3>
            <span className="font-mono text-[11px] text-[var(--text-muted)]">{job.id}</span>
          </div>
          <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1 text-[var(--text-secondary)] [&>dd]:text-right">
            <dt>{t.jobDetail.nodeAndGpus}</dt>
            <dd className="font-mono [overflow-wrap:anywhere]">
              {job.assigned_node || targetNode(job) || t.jobDetail.unassigned}
            </dd>
            <dt>{t.jobDetail.attempt}</dt>
            <dd className="tabular-nums">{job.attempt || '—'}</dd>
            <dt>{t.newJob.priority}</dt>
            <dd className="font-mono tabular-nums">{job.priority > 0 ? `+${job.priority}` : job.priority}</dd>
            <dt>{t.newJob.maxRetries}</dt>
            <dd className="tabular-nums">{job.max_retries}</dd>
            {!!job.started_at && (
              <>
                <dt>{t.jobDetail.started}</dt>
                <dd>{formatTimestamp(job.started_at)}</dd>
              </>
            )}
            {job.git_commit && (
              <>
                <dt>{t.jobDetail.commit}</dt>
                <dd className="flex flex-wrap items-center justify-end gap-2">
                  {job.git_dirty && <Badge variant="warning">{t.jobDetail.uncommitted}</Badge>}
                  <Hint text={job.git_commit}>
                    <code tabIndex={0}>{job.git_commit.slice(0, 10)}</code>
                  </Hint>
                </dd>
              </>
            )}
          </dl>
          <CommandBlock command={job.command} />
          <div className="flex flex-wrap items-center justify-end gap-2">
            <Button size="sm" variant="ghost" onClick={() => show('history')}>
              <History className="size-3.5" />{t.jobConfig.history}
            </Button>
            {!purgePending && canEditJob(job) && (
              <Button size="sm" variant="outline" onClick={() => show('edit')}>
                <Pencil className="size-3.5" />{t.jobConfig.edit}
              </Button>
            )}
          </div>
        </PopoverContent>
      </Popover>
      {dialog === 'edit' && <EditJobDialog job={job} nodes={nodes} onClose={() => setDialog(undefined)} onRefresh={onRefresh} />}
      {dialog === 'history' && <JobHistoryDialog job={job} selectedRevision={selectedRevision} onClose={() => setDialog(undefined)} />}
    </>
  );
}
