import { useControllerNow } from '../hooks/useControllerNow';
import type { RowActions } from '../hooks/useRowActions';
import { AlertTriangle } from 'lucide-react';
import { interpolate, useI18n } from '../i18n';
import { stageEta, stageView } from '../stageProgress';
import type { Batch, Job, Node } from '../types';
import { isOOMOrSigkill, isTerminalStatus, isWriteRestricted } from '../utils';
import { queueWarnings } from './analytics/queue';
import { JobRowActions } from './JobActions';
import { JobActivity } from './JobActivity';
import type { useJobSelection } from './JobSelection';
import { JobStatusBadge, PriorityBadge } from './StatusBadge';
import { TemporaryBadge } from './TemporaryBadge';
import { Badge } from './ui/badge';
import { StageBadge, StageValue } from './ui/progress';
import { Hint } from './ui/tooltip';

interface BatchJobRowProps {
  job: Job;
  batch: Batch;
  node?: Node;
  position?: number;
  canMove: boolean;
  canMoveWithinBatch: boolean;
  connected: boolean;
  isSelected: boolean;
  selection: ReturnType<typeof useJobSelection>;
  actions: RowActions;
  onSelectJob: (id: string) => void;
  onOpenNewJob: (batchId: string, job: Job) => void;
}

export function BatchJobRow({
  job, batch, node, position, canMove, canMoveWithinBatch, connected,
  isSelected, selection, actions, onSelectJob, onOpenNewJob,
}: BatchJobRowProps) {
  const { t } = useI18n();
  const oom = isOOMOrSigkill(job);
  const writeRestricted = isWriteRestricted(job);
  const disk = job.failure_kind === 'disk_guard';
  const guard = disk || job.failure_kind === 'vram_guard';
  const failureBadge = disk ? t.batches.diskGuardBadge : guard ? t.batches.vramGuardBadge : oom ? t.batches.oomBadge : writeRestricted ? t.batches.writeRestrictedBadge : undefined;
  const running = job.status === 'running';
  const stage = running ? stageView(job.progress) : undefined;
  const etaNow = useControllerNow(connected && running && (job.progress?.stage_eta_sec ?? 0) > 0);
  const eta = running ? stageEta(job.progress, etaNow, connected) : undefined;
  const [queueWarning] = queueWarnings(job, t.waiting);
  return (
    <div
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
        {/* Keep whole groups together. At medium widths telemetry drops to row 2 while stage stays with the actions; on narrow viewports stage also moves to row 2 so row 1 keeps room for status, name, and actions without overlap. */}
        <div className={`flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1 ${running ? '@max-[680px]/runtime:contents' : ''}`}>
          <div className="flex min-w-0 max-w-full items-center gap-2">
            <JobStatusBadge status={job.status} position={position} restarting={job.restarting} requeuing={job.requeuing} />
            <button type="button" aria-current={isSelected || undefined}
              disabled={selection.working}
              aria-pressed={!batch.purge_pending ? selection.ids?.has(job.id) : undefined}
              onClick={() => selection.ids && !batch.purge_pending ? selection.toggle([job]) : onSelectJob(job.id)}
              title={job.name} className="min-w-0 cursor-pointer line-clamp-2 break-all @min-[540px]/runtime:line-clamp-1 text-left text-xs font-semibold text-[var(--text-primary)] after:absolute after:inset-0 focus-visible:after:ring-2 focus-visible:after:ring-inset focus-visible:after:ring-[var(--accent)]">
              {job.name}
            </button>
            {running && !!batch.ttl_sec && <TemporaryBadge batch={batch} />}
            {!isTerminalStatus(job.status) && job.priority !== (batch.priority ?? 0) && (
              <PriorityBadge priority={job.priority} className="rounded" />
            )}
            {failureBadge && (
              <Badge variant={oom || guard ? 'destructive' : 'warning'} className="shrink-0 rounded px-1.5 py-0 text-[10px] @max-[420px]:px-1">
                <AlertTriangle className="h-3 w-3" />
                <span className="@max-[420px]:sr-only">{failureBadge}</span>
              </Badge>
            )}
            {job.attempt > 1 && (
              <Badge variant="warning" className="shrink-0 rounded px-1.5 py-0 font-mono text-[10px] tabular-nums @max-[480px]:hidden">
                {interpolate(t.batches.retryCount, {
                  n: job.attempt,
                })}
              </Badge>
            )}
          </div>

          <div className="col-span-full flex min-w-0 max-w-full flex-auto flex-wrap items-center gap-x-1.5 gap-y-1 text-[11px] text-[var(--text-muted)] empty:hidden">
            <JobActivity job={job} node={node} connected={connected} />
            {queueWarning ? (
              <span className="truncate text-[var(--warning-text)]">{queueWarning}</span>
            ) : job.status === 'collecting' && job.exit_code !== undefined ? (
              <span className="truncate">{t.jobDetail.exitCode} {job.exit_code}</span>
            ) : job.status === 'failed' && (job.failure_reason || failureBadge) ? (
              <span className="truncate text-[var(--danger-text)]/90">
                {oom && job.exit_code !== undefined
                  ? `${t.jobDetail.exitCode} ${job.exit_code}`
                  : writeRestricted
                    ? t.batches.writeRestrictedReason
                    : job.failure_reason}
              </span>
            ) : null}
            {stage && (
              <div className="relative ml-auto flex min-w-0 max-w-full items-center gap-1.5 pl-1 whitespace-nowrap tabular-nums text-[var(--text-secondary)] @min-[540px]/runtime:hidden">
                <div className="flex min-w-0 max-w-36">
                  <StageBadge stage={stage} />
                </div>
                <StageValue stage={stage} />
              </div>
            )}
          </div>
        </div>
        {(stage || !selection.ids) && (
          <div className="relative col-start-2 row-start-1 flex items-center justify-end gap-1.5">
            {stage && (
              <div className="hidden min-w-0 items-center gap-1.5 whitespace-nowrap tabular-nums text-[var(--text-secondary)] @min-[540px]/runtime:flex">
                <div className="flex min-w-0 max-w-36 @min-[680px]/runtime:max-w-60">
                  <StageBadge stage={stage} />
                </div>
                <StageValue stage={stage} />
                {eta && (
                  <Hint text={`${t.activity.stageFinishAt} ${eta.finishAt}`}>
                    <span className="hidden font-mono text-[11px] text-[var(--text-muted)] @min-[600px]/runtime:inline">
                      ~{eta.duration}
                    </span>
                  </Hint>
                )}
              </div>
            )}
            {!selection.ids && (
              <JobRowActions
                job={job}
                purgePending={batch.purge_pending}
                canMove={canMove}
                canMoveWithinBatch={canMoveWithinBatch}
                actions={actions}
                onCopy={() => onOpenNewJob('', job)}
              />
            )}
          </div>
        )}
      </div>
    </div>
  );
}
