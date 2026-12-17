import { Timer } from 'lucide-react';
import { usePreviewPopover } from '../hooks/usePreviewPopover';
import { interpolate, useI18n } from '../i18n';
import type { Batch } from '../types';
import { formatTimestamp } from '../utils';
import { Popover, PopoverContent, PopoverTrigger } from './ui/popover';

export function retentionDuration(seconds: number) {
  const h = Math.floor(seconds / 3600);
  const m = Math.floor(seconds / 60) % 60;
  const s = seconds % 60;
  return [h && `${h}h`, m && `${m}m`, s && `${s}s`].filter(Boolean).join(' ');
}

export function RetentionDescription({ batch }: { batch: Batch }) {
  const { t: { retention } } = useI18n();
  if (batch.expires_at) return interpolate(retention.expires, { time: formatTimestamp(batch.expires_at) });
  if (!batch.ttl_sec) return retention.global;
  if (batch.archived) return retention.held;
  return interpolate(retention.after, { duration: retentionDuration(batch.ttl_sec) });
}

export function TemporaryBadge({ batch }: { batch: Batch }) {
  const { t: { retention: labels } } = useI18n();
  const panel = usePreviewPopover();
  if (!batch.ttl_sec || batch.purge_pending) return null;
  return (
    <Popover {...panel.root}>
      <PopoverTrigger asChild>
        <button type="button" {...panel.trigger} aria-label={labels.temporary}
          className="relative z-10 inline-flex shrink-0 cursor-pointer items-center gap-1 rounded-md bg-[var(--accent-soft)] px-1.5 py-0.5 text-[10px] font-medium leading-4 text-[var(--accent)] hover:ring-1 focus-visible:ring-2">
          <Timer className="size-3" />{labels.temporary}
        </button>
      </PopoverTrigger>
      <PopoverContent {...panel.panel} side="top" aria-label={labels.temporary}
        className="w-fit max-w-64 px-3 py-2 text-xs leading-relaxed">
        <RetentionDescription batch={batch} />
      </PopoverContent>
    </Popover>
  );
}
