import { useId, useRef, useState } from 'react';
import { Square } from 'lucide-react';
import { api } from '../api';
import { useI18n } from '../i18n';
import { cn } from '../lib/utils';
import type { Job } from '../types';
import { Button } from './ui/button';
import { ConfirmPopover } from './ui/ConfirmPopover';
import { ConfirmQuestion } from './ui/ConfirmQuestion';
import { errMessage, useFeedback } from './ui/feedback';
import { Popover, PopoverContent, PopoverTrigger } from './ui/popover';
import { Hint } from './ui/tooltip';

interface CancelJobButtonProps {
  job: Job;
  compact?: boolean;
  disabled?: boolean;
  onRefresh: () => void;
}

const popoverActionStyle =
  'h-9 w-full rounded-none border-0 px-3 text-[13px] focus-visible:ring-inset pointer-coarse:h-11';

export function CancelJobButton({ job, compact, disabled, onRefresh }: CancelJobButtonProps) {
  const { t } = useI18n();
  const feedback = useFeedback();
  const [sending, setSending] = useState(false);
  const [open, setOpen] = useState(false);
  const dismissRef = useRef<HTMLButtonElement>(null);
  const titleId = useId();

  const awaitingDispatch = job.status === 'queued' && !job.execution_id;
  const label = awaitingDispatch ? t.batches.cancelTooltip : t.batches.stopTooltip;

  async function runAction(action: () => Promise<unknown>) {
    if (disabled || sending) return;
    setSending(true);
    try {
      await action();
      onRefresh();
    } catch (err) {
      feedback.error(`${t.common.actionFailed}: ${errMessage(err)}`);
    } finally {
      setSending(false);
    }
  }

  const trigger = (
    <Button
      type="button"
      size={compact ? 'icon-sm' : 'sm'}
      variant={compact ? 'ghost' : 'destructive'}
      aria-label={label}
      disabled={disabled || sending}
      className={compact
        ? 'hover:text-[var(--danger-text)] pointer-coarse:size-9'
        : '@max-[390px]:size-8 @max-[390px]:px-0 pointer-coarse:min-h-10 pointer-coarse:min-w-10'}
    >
      <Square className="size-3.5" />
      {!compact && <span className="@max-[390px]:hidden">{awaitingDispatch ? t.batches.cancel : t.batches.stop}</span>}
    </Button>
  );

  if (awaitingDispatch) {
    return (
      <ConfirmPopover
        key={`${job.status}:${job.execution_id}:${job.attempt}`}
        hint={label}
        question={t.batches.cancelQuestion}
        name={job.name || job.id}
        dismissLabel={t.batches.keepQueued}
        confirmLabel={t.batches.cancelTooltip}
        onConfirm={() => runAction(() => api.cancelJob(job.id))}
      >
        {trigger}
      </ConfirmPopover>
    );
  }

  return (
    <Popover key={`${job.status}:${job.execution_id}:${job.attempt}`} open={open} onOpenChange={setOpen}>
      <Hint text={label}>
        <PopoverTrigger asChild>{trigger}</PopoverTrigger>
      </Hint>
      <PopoverContent
        aria-labelledby={titleId}
        className="w-60 p-0"
        onOpenAutoFocus={(e) => {
          e.preventDefault();
          dismissRef.current?.focus();
        }}
      >
        <p
          id={titleId}
          className="px-4 py-3.5 text-center text-[13px] leading-6 font-medium text-balance pointer-coarse:text-sm"
        >
          <ConfirmQuestion template={t.batches.stopQuestion} name={job.name || job.id} />
        </p>
        <div className="divide-y divide-[var(--border-hairline)] border-t border-[var(--border-hairline)]">
          <Button
            type="button"
            variant="ghost"
            disabled={Boolean(job.requeuing)}
            className={cn(popoverActionStyle, 'text-[var(--accent)] hover:bg-[var(--accent-soft)] hover:text-[var(--accent)]')}
            onClick={() => {
              setOpen(false);
              void runAction(() => api.requeueJob(job.id));
            }}
          >
            {t.batches.stopAndRequeue}
          </Button>
          <Button
            type="button"
            variant="ghost"
            className={cn(popoverActionStyle, 'text-[var(--danger-text)] hover:bg-[var(--danger-soft)] hover:text-[var(--danger-text)]')}
            onClick={() => {
              setOpen(false);
              void runAction(() => api.cancelJob(job.id));
            }}
          >
            {t.batches.stopAndCancel}
          </Button>
          <Button
            ref={dismissRef}
            type="button"
            variant="ghost"
            className={cn(popoverActionStyle, 'text-[var(--text-secondary)]')}
            onClick={() => setOpen(false)}
          >
            {t.batches.keepRunning}
          </Button>
        </div>
      </PopoverContent>
    </Popover>
  );
}
