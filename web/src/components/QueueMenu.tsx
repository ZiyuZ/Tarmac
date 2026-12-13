import { useState } from 'react';
import { ArrowDownToLine, ArrowDownUp, ArrowUpToLine, Ellipsis, ListStart, Pause, Play } from 'lucide-react';
import { useI18n } from '../i18n';
import { Button } from './ui/button';
import { Popover, PopoverContent, PopoverTrigger } from './ui/popover';
import { Hint } from './ui/tooltip';

type Move = (action: 'front' | 'back', scope?: 'batch') => void;

type QueueMenuProps = { disabled: boolean } & (
  | { target: 'job'; canMoveWithinBatch: boolean; onMove: Move }
  | { target: 'batch'; paused: boolean; onTogglePause: () => void; onMove?: Move }
);

export function QueueMenu(props: QueueMenuProps) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const { disabled, onMove } = props;
  const batch = props.target === 'batch';
  const label = batch ? t.batches.batchScheduling : t.batches.reorderJob;
  const TriggerIcon = batch ? Ellipsis : ArrowDownUp;
  const move: Move = (action, scope) => {
    setOpen(false);
    onMove?.(action, scope);
  };

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <Hint text={label}>
        <PopoverTrigger asChild>
          <Button variant="ghost" size="icon-sm" aria-label={label} disabled={disabled}
            className="text-[var(--text-muted)] data-[state=open]:bg-[var(--bg-hover)]">
            <TriggerIcon className="h-4 w-4" />
          </Button>
        </PopoverTrigger>
      </Hint>
      <PopoverContent aria-label={label} className="w-max min-w-36 rounded-lg p-1">
        {batch && (
          <Button variant="ghost" className="flex h-auto w-full justify-start gap-2 py-2 text-left"
            aria-label={props.paused ? t.batches.resumeBatch : t.batches.pauseBatch}
            disabled={disabled} onClick={() => {
              setOpen(false);
              props.onTogglePause();
            }}>
            {props.paused ? <Play className="h-3.5 w-3.5" /> : <Pause className="h-3.5 w-3.5" />}
            <span>
              {props.paused ? t.batches.resumeBatch : t.batches.pauseBatch}
              <span className="mt-0.5 block text-[11px] font-normal text-[var(--text-muted)]">
                {props.paused ? t.batches.resumeBatchHint : t.batches.pauseBatchHint}
              </span>
            </span>
          </Button>
        )}
        {batch && onMove && <div className="mx-2 my-1 border-t border-[var(--border-hairline)]" />}
        {!batch && props.canMoveWithinBatch && (
          <Button variant="ghost" className="flex h-9 w-full justify-start gap-2"
            disabled={disabled} onClick={() => move('front', 'batch')}>
            <ListStart className="h-3.5 w-3.5" />
            {t.batches.firstInBatch}
          </Button>
        )}
        {onMove && (
          <>
            <Button variant="ghost" className="flex h-9 w-full justify-start gap-2"
              disabled={disabled} onClick={() => move('front')}>
              <ArrowUpToLine className="h-3.5 w-3.5" />
              {batch ? t.batches.batchFront : t.batches.queueFront}
            </Button>
            <Button variant="ghost" className="flex h-9 w-full justify-start gap-2"
              disabled={disabled} onClick={() => move('back')}>
              <ArrowDownToLine className="h-3.5 w-3.5" />
              {batch ? t.batches.batchBack : t.batches.queueBack}
            </Button>
          </>
        )}
      </PopoverContent>
    </Popover>
  );
}
