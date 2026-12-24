import type { useRowActions } from '../hooks/useRowActions';
import { AlertTriangle, Copy, RotateCcw } from 'lucide-react';
import { api } from '../api';
import { interpolate, useI18n } from '../i18n';
import { stageEta, stageView } from '../stageProgress';
import type { Batch, Job, Node } from '../types';
import { canCancelJob, canRestartJob, isOOMOrSigkill, isTerminalStatus, isWriteRestricted } from '../utils';
import { queueWarnings } from './analytics/queue';
import { CancelJobButton } from './CancelJobButton';
import { JobActionsMenu } from './JobActionsMenu';
import { RestartJobButton } from './RestartJobButton';
import { JobActivity } from './JobActivity';
import type { useJobSelection } from './JobSelection';
import { QueueMenu } from './QueueMenu';
import { JobStatusBadge, PriorityBadge } from './StatusBadge';
import { TemporaryBadge } from './TemporaryBadge';
import { Badge } from './ui/badge';
import { Button } from './ui/button';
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
  etaNow?: number;
  isSelected: boolean;
  selection: ReturnType<typeof useJobSelection>;
  actions: ReturnType<typeof useRowActions>;
  onSelectJob: (id: string) => void;
  onOpenNewJob: (batchId: string, job: Job) => void;
  onRefresh: () => void;
}

export function BatchJobRow({
  job, batch, node, position, canMove, canMoveWithinBatch, connected, etaNow,
  isSelected, selection, actions, onSelectJob, onOpenNewJob, onRefresh,
}: BatchJobRowProps) {
  const { t } = useI18n();
  const oom = isOOMOrSigkill(job);
  const writeRestricted = isWriteRestricted(job);
  const running = job.status === 'running';
  const stage = running ? stageView(job.progress) : undefined;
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
              className="cursor-pointer truncate text-left text-xs font-semibold text-[var(--text-primary)] after:absolute after:inset-0 focus-visible:after:ring-2 focus-visible:after:ring-inset focus-visible:after:ring-[var(--accent)]">
              {job.name}
            </button>
            {running && !!batch.ttl_sec && <TemporaryBadge batch={batch} />}
            {!isTerminalStatus(job.status) && job.priority !== (batch.priority ?? 0) && (
              <PriorityBadge priority={job.priority} className="rounded" />
            )}
            {oom && (
              <Badge variant="destructive" className="shrink-0 rounded px-1.5 py-0 text-[10px] @max-[420px]:px-1">
                <AlertTriangle className="h-3 w-3" />
                <span className="@max-[420px]:sr-only">{t.batches.oomBadge}</span>
              </Badge>
            )}
            {writeRestricted && (
              <Badge variant="warning" className="shrink-0 rounded px-1.5 py-0 text-[10px] @max-[420px]:px-1">
                <AlertTriangle className="h-3 w-3" />
                <span className="@max-[420px]:sr-only">{t.batches.writeRestrictedBadge}</span>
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
            ) : job.status === 'failed' && job.failure_reason ? (
              <span className="truncate text-[var(--danger-text)]/90">
                {oom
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
              <>
                <div className="@min-[440px]/runtime:hidden">
                  <JobActionsMenu
                    job={job}
                    batch={batch}
                    canMove={canMove}
                    canMoveWithinBatch={canMoveWithinBatch}
                    actions={actions}
                    onOpenNewJob={onOpenNewJob}
                  />
                </div>
                <div className="hidden items-center justify-end gap-0.5 opacity-80 transition-opacity group-hover:opacity-100 @min-[440px]/runtime:flex">
                  <Hint text={t.jobActions.copy}>
                    <Button size="icon-sm" variant="ghost" aria-label={t.jobActions.copy}
                      onClick={() => onOpenNewJob('', job)}>
                      <Copy className="h-3.5 w-3.5" />
                    </Button>
                  </Hint>
                  {canMove && (
                    <QueueMenu target="job" disabled={actions.busy.size > 0}
                      canMoveWithinBatch={canMoveWithinBatch}
                      onMove={(action, scope) => actions.run(job.id, () => api.reorderJob(job.id, action, scope))} />
                  )}
                  {!batch.purge_pending && (canRestartJob(job) || job.restarting) && (
                    <RestartJobButton compact job={job} disabled={actions.busy.has(job.id)} onRefresh={onRefresh} />
                  )}
                  {canCancelJob(job.status) && (
                    <CancelJobButton compact job={job} disabled={actions.busy.has(job.id)} onRefresh={onRefresh} />
                  )}
                  {!batch.purge_pending && isTerminalStatus(job.status) && (
                    <Hint text={t.batches.retryTooltip}>
                      <Button
                        size="icon-sm"
                        aria-label={t.batches.retryTooltip}
                        variant="ghost"
                        disabled={actions.busy.has(job.id)}
                        onClick={() => actions.run(job.id, () => api.retryJob(job.id))}
                      >
                        <RotateCcw className="h-3.5 w-3.5" />
                      </Button>
                    </Hint>
                  )}
                </div>
              </>
            )}
          </div>
        )}
      </div>
    </div>
  );
}
