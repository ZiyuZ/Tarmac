import { useState } from 'react';
import { Square } from 'lucide-react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type { Job } from '../types';
import { Button } from './ui/button';
import { ConfirmPopover } from './ui/ConfirmPopover';
import { errMessage, useFeedback } from './ui/feedback';

interface CancelJobButtonProps {
  job: Job;
  compact?: boolean;
  disabled?: boolean;
  onRefresh: () => void;
}

export function CancelJobButton({ job, compact, disabled, onRefresh }: CancelJobButtonProps) {
  const { t } = useI18n();
  const feedback = useFeedback();
  const [sending, setSending] = useState(false);
  const queued = job.status === 'queued';
  const label = queued ? t.batches.cancelTooltip : t.batches.stopTooltip;

  async function cancelJob() {
    if (disabled || sending) return;
    setSending(true);
    try {
      await api.cancelJob(job.id);
      onRefresh();
    } catch (err) {
      feedback.error(`${t.common.actionFailed}: ${errMessage(err)}`);
    } finally {
      setSending(false);
    }
  }

  return (
    <ConfirmPopover
      key={`${job.status}:${job.execution_id}:${job.attempt}`}
      hint={label}
      question={queued ? t.batches.cancelQuestion : t.batches.stopQuestion}
      name={job.name || job.id}
      dismissLabel={queued ? t.batches.keepQueued : t.common.cancel}
      confirmLabel={queued ? t.batches.cancelTooltip : t.common.confirmStop}
      onConfirm={cancelJob}
    >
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
        {!compact && <span className="@max-[390px]:hidden">{queued ? t.batches.cancel : t.batches.stop}</span>}
      </Button>
    </ConfirmPopover>
  );
}
