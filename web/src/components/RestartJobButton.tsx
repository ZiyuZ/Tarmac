import { useState } from 'react';
import { RefreshCw } from 'lucide-react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type { Job } from '../types';
import { Button } from './ui/button';
import { ConfirmPopover } from './ui/ConfirmPopover';
import { errMessage, useFeedback } from './ui/feedback';

interface RestartJobButtonProps {
  job: Job;
  compact?: boolean;
  disabled?: boolean;
  onRefresh: () => void;
}

export function RestartJobButton({ job, compact, disabled, onRefresh }: RestartJobButtonProps) {
  const { t } = useI18n();
  const feedback = useFeedback();
  const [sending, setSending] = useState(false);
  const busy = Boolean(disabled || sending || job.restarting);
  const label = job.restarting ? t.status.restarting : t.batches.restartTooltip;

  async function restartJob() {
    if (busy) return;
    setSending(true);
    try {
      await api.restartJob(job.id);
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
      question={t.batches.restartQuestion}
      name={job.name || job.id}
      dismissLabel={t.common.cancel}
      confirmLabel={t.batches.confirmRestart}
      onConfirm={restartJob}
    >
      <Button
        type="button"
        size={compact ? 'icon-sm' : 'sm'}
        variant={compact ? 'ghost' : 'outline'}
        aria-label={label}
        disabled={busy}
        className={compact
          ? 'hover:text-[var(--text-primary)] pointer-coarse:size-9'
          : '@max-[390px]:size-8 @max-[390px]:px-0 pointer-coarse:min-h-10 pointer-coarse:min-w-10'}
      >
        <RefreshCw className={`size-3.5 ${job.restarting || sending ? 'animate-spin' : ''}`} />
        {!compact && <span className="@max-[390px]:hidden">{t.batches.restart}</span>}
      </Button>
    </ConfirmPopover>
  );
}
