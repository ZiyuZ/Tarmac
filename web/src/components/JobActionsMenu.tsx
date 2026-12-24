import { useState } from 'react';
import {
  ArrowDownToLine,
  ArrowUpToLine,
  Copy,
  CornerUpLeft,
  Ellipsis,
  ListStart,
  RefreshCw,
  RotateCcw,
  Square,
} from 'lucide-react';
import { api } from '../api';
import type { useRowActions } from '../hooks/useRowActions';
import { useI18n } from '../i18n';
import type { Batch, Job } from '../types';
import { canCancelJob, canRestartJob, isTerminalStatus } from '../utils';
import { Button } from './ui/button';
import { ConfirmQuestion } from './ui/ConfirmQuestion';
import { useFeedback } from './ui/feedback';
import { Popover, PopoverContent, PopoverTrigger } from './ui/popover';
import { Hint } from './ui/tooltip';

interface JobActionsMenuProps {
  job: Job;
  batch: Batch;
  canMove: boolean;
  canMoveWithinBatch: boolean;
  actions: ReturnType<typeof useRowActions>;
  onOpenNewJob: (batchId: string, job: Job) => void;
}

export function JobActionsMenu({
  job,
  batch,
  canMove,
  canMoveWithinBatch,
  actions,
  onOpenNewJob,
}: JobActionsMenuProps) {
  const { t } = useI18n();
  const feedback = useFeedback();
  const [open, setOpen] = useState(false);

  const jobBusy = actions.busy.has(job.id);
  const reorderBusy = actions.busy.size > 0;
  const showRestart = !batch.purge_pending && (canRestartJob(job) || job.restarting);
  const showCancel = canCancelJob(job.status);
  const showRetry = !batch.purge_pending && isTerminalStatus(job.status);
  const awaitingDispatch = job.status === 'queued' && !job.execution_id;
  const hasLifecycle = showRestart || showCancel;
  const jobName = job.name || job.id;

  const closeThen = (fn: () => void) => () => {
    setOpen(false);
    fn();
  };

  async function confirmAndRun(
    template: string,
    confirmLabel: string,
    request: () => Promise<unknown>,
    destructive?: boolean,
  ) {
    setOpen(false);
    const ok = await feedback.confirm({
      title: <ConfirmQuestion template={template} name={jobName} />,
      confirmLabel,
      destructive,
    });
    if (!ok) return;
    void actions.run(job.id, request);
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <Hint text={t.batches.moreActions}>
        <PopoverTrigger asChild>
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-label={t.batches.moreActions}
            className="text-[var(--text-muted)] data-[state=open]:bg-[var(--bg-hover)] pointer-coarse:size-9"
          >
            <Ellipsis className="h-4 w-4" />
          </Button>
        </PopoverTrigger>
      </Hint>
      <PopoverContent aria-label={t.batches.moreActions} align="end" className="w-max min-w-44 rounded-lg p-1">
        <Button
          type="button"
          variant="ghost"
          className="flex h-8 w-full justify-start gap-2 pointer-coarse:h-10"
          onClick={closeThen(() => onOpenNewJob('', job))}
        >
          <Copy className="h-3.5 w-3.5 text-[var(--text-muted)]" />
          {t.jobActions.copy}
        </Button>

        {showRetry && (
          <Button
            type="button"
            variant="ghost"
            className="flex h-8 w-full justify-start gap-2 pointer-coarse:h-10"
            disabled={jobBusy}
            onClick={closeThen(() => void actions.run(job.id, () => api.retryJob(job.id)))}
          >
            <RotateCcw className="h-3.5 w-3.5 text-[var(--text-muted)]" />
            {t.batches.retryTooltip}
          </Button>
        )}

        {canMove && (
          <>
            <div className="mx-2 my-1 border-t border-[var(--border-hairline)]" />
            {canMoveWithinBatch && (
              <Button
                type="button"
                variant="ghost"
                className="flex h-8 w-full justify-start gap-2 pointer-coarse:h-10"
                disabled={reorderBusy}
                onClick={closeThen(() => void actions.run(job.id, () => api.reorderJob(job.id, 'front', 'batch')))}
              >
                <ListStart className="h-3.5 w-3.5 text-[var(--text-muted)]" />
                {t.batches.firstInBatch}
              </Button>
            )}
            <Button
              type="button"
              variant="ghost"
              className="flex h-8 w-full justify-start gap-2 pointer-coarse:h-10"
              disabled={reorderBusy}
              onClick={closeThen(() => void actions.run(job.id, () => api.reorderJob(job.id, 'front')))}
            >
              <ArrowUpToLine className="h-3.5 w-3.5 text-[var(--text-muted)]" />
              {t.batches.queueFront}
            </Button>
            <Button
              type="button"
              variant="ghost"
              className="flex h-8 w-full justify-start gap-2 pointer-coarse:h-10"
              disabled={reorderBusy}
              onClick={closeThen(() => void actions.run(job.id, () => api.reorderJob(job.id, 'back')))}
            >
              <ArrowDownToLine className="h-3.5 w-3.5 text-[var(--text-muted)]" />
              {t.batches.queueBack}
            </Button>
          </>
        )}

        {hasLifecycle && (
          <>
            <div className="mx-2 my-1 border-t border-[var(--border-hairline)]" />
            {showRestart && (
              <Button
                type="button"
                variant="ghost"
                className="flex h-8 w-full justify-start gap-2 pointer-coarse:h-10"
                disabled={jobBusy || Boolean(job.restarting)}
                onClick={() => void confirmAndRun(
                  t.batches.restartQuestion,
                  t.batches.confirmRestart,
                  () => api.restartJob(job.id),
                )}
              >
                <RefreshCw className={`h-3.5 w-3.5 text-[var(--text-muted)] ${job.restarting ? 'animate-spin' : ''}`} />
                {job.restarting ? t.status.restarting : t.batches.restartTooltip}
              </Button>
            )}
            {showCancel && awaitingDispatch && (
              <Button
                type="button"
                variant="ghost"
                className="flex h-8 w-full justify-start gap-2 text-[var(--danger-text)] hover:text-[var(--danger-text)] pointer-coarse:h-10"
                disabled={jobBusy}
                onClick={() => void confirmAndRun(
                  t.batches.cancelQuestion,
                  t.batches.cancelTooltip,
                  () => api.cancelJob(job.id),
                  true,
                )}
              >
                <Square className="h-3.5 w-3.5" />
                {t.batches.cancelTooltip}
              </Button>
            )}
            {showCancel && !awaitingDispatch && (
              <>
                <Button
                  type="button"
                  variant="ghost"
                  className="flex h-8 w-full justify-start gap-2 text-[var(--accent)] hover:text-[var(--accent)] pointer-coarse:h-10"
                  disabled={jobBusy || Boolean(job.requeuing)}
                  onClick={closeThen(() => void actions.run(job.id, () => api.requeueJob(job.id)))}
                >
                  <CornerUpLeft className="h-3.5 w-3.5" />
                  {t.batches.stopAndRequeue}
                </Button>
                <Button
                  type="button"
                  variant="ghost"
                  className="flex h-8 w-full justify-start gap-2 text-[var(--danger-text)] hover:text-[var(--danger-text)] pointer-coarse:h-10"
                  disabled={jobBusy}
                  onClick={() => void confirmAndRun(
                    t.batches.stopQuestion,
                    t.batches.stopAndCancel,
                    () => api.cancelJob(job.id),
                    true,
                  )}
                >
                  <Square className="h-3.5 w-3.5" />
                  {t.batches.stopAndCancel}
                </Button>
              </>
            )}
          </>
        )}
      </PopoverContent>
    </Popover>
  );
}
