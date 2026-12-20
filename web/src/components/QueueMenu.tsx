import { useState } from 'react';
import {
  Archive,
  ArchiveRestore,
  ArrowDownToLine,
  ArrowDownUp,
  ArrowUpToLine,
  Ban,
  Copy,
  Ellipsis,
  ListStart,
  Pause,
  Play,
  RotateCcw,
  Settings2,
  Trash2,
} from 'lucide-react';
import { useI18n } from '../i18n';
import { Button } from './ui/button';
import { Popover, PopoverContent, PopoverTrigger } from './ui/popover';
import { Hint } from './ui/tooltip';

type Move = (action: 'front' | 'back', scope?: 'batch') => void;

type QueueMenuProps = { disabled: boolean } & (
  | { target: 'job'; canMoveWithinBatch: boolean; onMove: Move }
  | {
      target: 'batch';
      paused: boolean;
      canSchedule?: boolean;
      onTogglePause?: () => void;
      onMove?: Move;
      onConfig?: () => void;
      onCopyName?: () => void;
      onArchive?: () => void;
      onUnarchive?: () => void;
      onCancelBatch?: () => void;
      onPurge?: () => void;
      purgePending?: boolean;
      purgeLabel?: string;
    }
);

export function QueueMenu(props: QueueMenuProps) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const { disabled, onMove } = props;
  const batch = props.target === 'batch';
  const label = batch ? t.batches.moreActions : t.batches.reorderJob;
  const TriggerIcon = batch ? Ellipsis : ArrowDownUp;
  const move: Move = (action, scope) => {
    setOpen(false);
    onMove?.(action, scope);
  };
  const closeThen = (fn?: () => void) => () => {
    setOpen(false);
    fn?.();
  };

  const hasSchedule = batch && !!props.canSchedule && (!!props.onTogglePause || !!onMove);
  const hasLifecycle = batch && (!!props.onArchive || !!props.onUnarchive || !!props.onCancelBatch || !!props.onPurge);

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <Hint text={label}>
        <PopoverTrigger asChild>
          <Button
            variant="ghost"
            size="icon-sm"
            aria-label={label}
            disabled={disabled}
            className="text-[var(--text-muted)] data-[state=open]:bg-[var(--bg-hover)]"
          >
            <TriggerIcon className="h-4 w-4" />
          </Button>
        </PopoverTrigger>
      </Hint>
      <PopoverContent aria-label={label} className="w-max min-w-44 rounded-lg p-1">
        {batch && (
          <>
            {props.onConfig && (
              <Button
                variant="ghost"
                className="flex h-8 w-full justify-start gap-2"
                aria-haspopup="dialog"
                disabled={disabled}
                onClick={closeThen(props.onConfig)}
              >
                <Settings2 className="h-3.5 w-3.5 text-[var(--text-muted)]" />
                {t.batches.configTitle}
              </Button>
            )}
            {props.onCopyName && (
              <Button
                variant="ghost"
                className="flex h-8 w-full justify-start gap-2"
                disabled={disabled}
                onClick={closeThen(props.onCopyName)}
              >
                <Copy className="h-3.5 w-3.5 text-[var(--text-muted)]" />
                {t.batches.copyName}
              </Button>
            )}
            {hasSchedule && (props.onConfig || props.onCopyName) && (
              <div className="mx-2 my-1 border-t border-[var(--border-hairline)]" />
            )}
            {hasSchedule && props.onTogglePause && (
              <Button
                variant="ghost"
                className="flex h-auto w-full justify-start gap-2 py-2 text-left"
                aria-label={props.paused ? t.batches.resumeBatch : t.batches.pauseBatch}
                disabled={disabled}
                onClick={closeThen(props.onTogglePause)}
              >
                {props.paused ? <Play className="h-3.5 w-3.5" /> : <Pause className="h-3.5 w-3.5" />}
                <span>
                  {props.paused ? t.batches.resumeBatch : t.batches.pauseBatch}
                  <span className="mt-0.5 block text-[11px] font-normal text-[var(--text-muted)]">
                    {props.paused ? t.batches.resumeBatchHint : t.batches.pauseBatchHint}
                  </span>
                </span>
              </Button>
            )}
          </>
        )}
        {!batch && props.canMoveWithinBatch && (
          <Button
            variant="ghost"
            className="flex h-9 w-full justify-start gap-2"
            disabled={disabled}
            onClick={() => move('front', 'batch')}
          >
            <ListStart className="h-3.5 w-3.5" />
            {t.batches.firstInBatch}
          </Button>
        )}
        {onMove && (!batch || props.canSchedule) && (
          <>
            <Button
              variant="ghost"
              className="flex h-8 w-full justify-start gap-2"
              disabled={disabled}
              onClick={() => move('front')}
            >
              <ArrowUpToLine className="h-3.5 w-3.5 text-[var(--text-muted)]" />
              {batch ? t.batches.batchFront : t.batches.queueFront}
            </Button>
            <Button
              variant="ghost"
              className="flex h-8 w-full justify-start gap-2"
              disabled={disabled}
              onClick={() => move('back')}
            >
              <ArrowDownToLine className="h-3.5 w-3.5 text-[var(--text-muted)]" />
              {batch ? t.batches.batchBack : t.batches.queueBack}
            </Button>
          </>
        )}
        {hasLifecycle && (
          <>
            <div className="mx-2 my-1 border-t border-[var(--border-hairline)]" />
            {props.onUnarchive && (
              <Button
                variant="ghost"
                className="flex h-8 w-full justify-start gap-2"
                disabled={disabled}
                onClick={closeThen(props.onUnarchive)}
              >
                <ArchiveRestore className="h-3.5 w-3.5 text-[var(--text-muted)]" />
                {t.batches.unarchiveTooltip}
              </Button>
            )}
            {props.onArchive && (
              <Button
                variant="ghost"
                className="flex h-8 w-full justify-start gap-2"
                disabled={disabled}
                onClick={closeThen(props.onArchive)}
              >
                <Archive className="h-3.5 w-3.5 text-[var(--text-muted)]" />
                {t.batches.archiveTooltip}
              </Button>
            )}
            {props.onCancelBatch && (
              <Button
                variant="ghost"
                className="flex h-8 w-full justify-start gap-2 text-[var(--danger-text)] hover:text-[var(--danger-text)]"
                aria-haspopup="dialog"
                disabled={disabled}
                onClick={closeThen(props.onCancelBatch)}
              >
                <Ban className="h-3.5 w-3.5" />
                {t.batches.cancelBatch}
              </Button>
            )}
            {props.onPurge && (
              <Button
                variant="ghost"
                className="flex h-8 w-full justify-start gap-2 text-[var(--danger-text)] hover:text-[var(--danger-text)]"
                disabled={disabled}
                onClick={closeThen(props.onPurge)}
              >
                {props.purgePending ? (
                  <RotateCcw className="h-3.5 w-3.5" />
                ) : (
                  <Trash2 className="h-3.5 w-3.5" />
                )}
                {props.purgeLabel || t.purge.remove}
              </Button>
            )}
          </>
        )}
      </PopoverContent>
    </Popover>
  );
}
