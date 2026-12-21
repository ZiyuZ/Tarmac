import type { JobStatus, NodeStatus } from '../types';
import { interpolate, useI18n } from '../i18n';
import { formatPriority } from '../utils';
import { Badge } from './ui/badge';

type BadgeVariant =
  'default' | 'success' | 'info' | 'sky' | 'indigo' | 'warning' | 'destructive' | 'muted';

const JOB_VARIANTS: Record<JobStatus, { variant: BadgeVariant; dot: string }> = {
  queued: { variant: 'default', dot: 'bg-slate-400 dark:bg-slate-500' },
  syncing: { variant: 'sky', dot: 'bg-sky-500' },
  running: { variant: 'info', dot: 'bg-blue-500' },
  collecting: { variant: 'indigo', dot: 'bg-indigo-500' },
  succeeded: { variant: 'success', dot: 'bg-emerald-500' },
  failed: { variant: 'destructive', dot: 'bg-rose-500' },
  cancelled: { variant: 'warning', dot: 'bg-amber-500' },
  blocked: { variant: 'muted', dot: 'bg-zinc-400' },
};

export function StatusDot({ status }: { status: JobStatus }) {
  return (
    <span
      aria-hidden="true"
      className={`h-1.5 w-1.5 shrink-0 rounded-full ${JOB_VARIANTS[status].dot}`}
    />
  );
}

export function JobStatusBadge({ status, position, restarting, requeuing }: { status: JobStatus; position?: number; restarting?: boolean; requeuing?: boolean }) {
  const { t } = useI18n();
  if (restarting) {
    return (
      <Badge variant="sky">
        <span className="h-1.5 w-1.5 rounded-full bg-sky-500 animate-pulse" />
        {t.status.restarting}
      </Badge>
    );
  }
  if (requeuing) {
    return (
      <Badge variant="warning">
        <span className="h-1.5 w-1.5 rounded-full bg-amber-500 animate-pulse" />
        {t.status.requeuing}
      </Badge>
    );
  }
  const s = JOB_VARIANTS[status] ?? JOB_VARIANTS.queued;
  return (
    <Badge variant={s.variant}>
      <span
        className={`h-1.5 w-1.5 rounded-full ${s.dot} ${['syncing', 'running', 'collecting'].includes(status) ? 'animate-pulse' : ''}`}
      />
      {t.status[status] ?? status}
      {position !== undefined && <span className="tabular-nums">#{position}</span>}
    </Badge>
  );
}

const NODE_VARIANTS: Record<NodeStatus, { variant: BadgeVariant; dot: string }> = {
  online: { variant: 'success', dot: 'bg-emerald-500' },
  starting: { variant: 'warning', dot: 'bg-amber-500 animate-pulse' },
  offline: { variant: 'default', dot: 'bg-slate-400' },
  error: { variant: 'destructive', dot: 'bg-rose-500' },
};

export function NodeStatusBadge({ status, paused }: { status: NodeStatus; paused?: boolean }) {
  const { t } = useI18n();
  const s = NODE_VARIANTS[status] ?? NODE_VARIANTS.offline;
  return (
    <span className="inline-flex items-center gap-1.5">
      <Badge variant={s.variant}>
        <span className={`h-1.5 w-1.5 rounded-full ${s.dot}`} />
        {t.status[status] ?? status}
      </Badge>
      {paused && <Badge variant="warning">{t.status.paused}</Badge>}
    </span>
  );
}

export function PriorityBadge({ priority, className }: { priority: number; className?: string }) {
  const { t } = useI18n();
  const variant: BadgeVariant = priority < 0 ? 'muted' : priority > 0 ? 'info' : 'default';
  return (
    <Badge
      variant={variant}
      className={`shrink-0 px-1.5 py-0 font-mono text-[10px] tabular-nums${className ? ` ${className}` : ''}`}
    >
      {interpolate(t.batches.priorityBadge, { n: formatPriority(priority) })}
    </Badge>
  );
}
