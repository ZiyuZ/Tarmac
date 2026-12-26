import { Copy, RefreshCw, RotateCcw, Square, type LucideIcon } from 'lucide-react';
import { api } from '../api';
import type { RowActions } from '../hooks/useRowActions';
import { useI18n } from '../i18n';
import type { Job } from '../types';
import { canCancelJob, canRestartJob, isAwaitingDispatch, isTerminalStatus } from '../utils';
import { QueueMenu, QueueMoves } from './QueueMenu';
import { ActionMenu, ActionMenuItem, ActionSeparator } from './ui/ActionMenu';
import { Button } from './ui/button';
import { ConfirmPopover } from './ui/ConfirmPopover';
import { Hint } from './ui/tooltip';

interface JobActionsProps {
  job: Job;
  actions: RowActions;
  purgePending?: boolean;
}

// All three layouts share the same eligibility, request and confirmation flow.
export function JobActions({ job, actions, purgePending, compact, closeMenu }: JobActionsProps & {
  compact?: boolean;
  closeMenu?: () => void;
}) {
  const { t } = useI18n();
  const b = t.batches;
  if (purgePending) return null;
  const busy = actions.busy.has(job.id);
  const queued = isAwaitingDispatch(job);
  const restartLabel = job.restarting ? t.status.restarting : b.restartTooltip;
  const stopLabel = queued ? b.cancelTooltip : b.stopTooltip;
  // Dismiss outstanding confirmations on a new attempt or a change of state.
  const key = [job.id, job.status, job.execution_id, job.attempt, job.config_revision, job.restarting, job.requeuing].join(':');
  const run = (request: (id: string) => Promise<unknown>) => () => {
    closeMenu?.();
    void actions.run(job.id, () => request(job.id));
  };

  function trigger(Icon: LucideIcon, label: string, text: string, options: {
    danger?: boolean;
    spinning?: boolean;
    onClick?: () => void;
  } = {}) {
    const { danger, spinning, onClick } = options;
    const disabled = busy || spinning;
    return closeMenu ? (
      <ActionMenuItem icon={Icon} danger={danger} disabled={disabled} onClick={onClick}>
        {label}
      </ActionMenuItem>
    ) : (
      <Button
        type="button"
        size={compact ? 'icon-sm' : 'sm'}
        variant={compact ? 'ghost' : danger ? 'destructive' : 'outline'}
        aria-label={label}
        disabled={disabled}
        onClick={onClick}
        className={compact
          ? `pointer-coarse:size-9 ${danger ? 'hover:text-[var(--danger-text)]' : ''}`
          : '@max-[390px]:size-8 @max-[390px]:px-0 pointer-coarse:min-h-10 pointer-coarse:min-w-10'}
      >
        <Icon className={`size-3.5 ${spinning ? 'animate-spin' : ''}`} />
        {!compact && <span className="@max-[390px]:hidden">{text}</span>}
      </Button>
    );
  }

  if (isTerminalStatus(job.status)) {
    return (
      <Hint text={closeMenu ? undefined : b.retryTooltip}>
        {trigger(RotateCcw, b.retryTooltip, b.retry, { onClick: run(api.retryJob) })}
      </Hint>
    );
  }

  return (
    <>
      {(canRestartJob(job) || job.restarting) && (
        <ConfirmPopover
          key={`restart:${key}`}
          hint={closeMenu ? undefined : restartLabel}
          question={b.restartQuestion}
          name={job.name || job.id}
          dismissLabel={t.common.cancel}
          confirmLabel={b.confirmRestart}
          disabled={busy || job.restarting}
          onConfirm={run(api.restartJob)}
        >
          {trigger(RefreshCw, restartLabel, b.restart, { spinning: job.restarting })}
        </ConfirmPopover>
      )}
      {canCancelJob(job.status) && (
        <ConfirmPopover
          key={`stop:${key}`}
          hint={closeMenu ? undefined : stopLabel}
          question={queued ? b.cancelQuestion : b.stopQuestion}
          name={job.name || job.id}
          dismissLabel={queued ? b.keepQueued : b.keepRunning}
          confirmLabel={queued ? b.cancelTooltip : b.stopAndCancel}
          disabled={busy}
          onConfirm={run(api.cancelJob)}
          alternative={queued ? undefined : {
            label: b.stopAndRequeue,
            disabled: job.requeuing,
            onSelect: run(api.requeueJob),
          }}
        >
          {trigger(Square, stopLabel, queued ? b.cancel : b.stop, { danger: true })}
        </ConfirmPopover>
      )}
    </>
  );
}

export function JobRowActions({ canMove, canMoveWithinBatch, onCopy, ...props }: JobActionsProps & {
  canMove: boolean;
  canMoveWithinBatch: boolean;
  onCopy: () => void;
}) {
  const { t } = useI18n();
  const { actions, job } = props;
  const move = (action: 'front' | 'back', scope?: 'batch') =>
    actions.run(job.id, () => api.reorderJob(job.id, action, scope));
  const disabled = actions.busy.size > 0;
  return (
    <>
      <div className="@min-[440px]/runtime:hidden">
        <ActionMenu label={t.batches.moreActions}>
          {(close) => (
            <>
              <ActionMenuItem icon={Copy} onClick={() => { close(); onCopy(); }}>
                {t.jobActions.copy}
              </ActionMenuItem>
              {canMove && (
                <>
                  <ActionSeparator />
                  <QueueMoves
                    canMoveWithinBatch={canMoveWithinBatch}
                    disabled={disabled}
                    onMove={(action, scope) => { close(); void move(action, scope); }}
                  />
                </>
              )}
              {!props.purgePending && <ActionSeparator />}
              <JobActions {...props} closeMenu={close} />
            </>
          )}
        </ActionMenu>
      </div>
      <div className="hidden items-center justify-end gap-0.5 opacity-80 transition-opacity group-hover:opacity-100 @min-[440px]/runtime:flex">
        <Hint text={t.jobActions.copy}>
          <Button size="icon-sm" variant="ghost" aria-label={t.jobActions.copy} onClick={onCopy} className="pointer-coarse:size-9">
            <Copy className="size-3.5" />
          </Button>
        </Hint>
        {canMove && (
          <QueueMenu target="job" disabled={disabled} canMoveWithinBatch={canMoveWithinBatch} onMove={move} />
        )}
        <JobActions {...props} compact />
      </div>
    </>
  );
}
