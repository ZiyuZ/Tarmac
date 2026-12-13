import { useState } from 'react';
import { ArrowDownToLine, ArrowDownUp, ArrowUpToLine, ListStart } from 'lucide-react';
import { useI18n } from '../i18n';
import { Button } from './ui/button';
import { Popover, PopoverContent, PopoverTrigger } from './ui/popover';
import { Hint } from './ui/tooltip';

interface QueueMenuProps {
  target: 'job' | 'batch';
  canMoveWithinBatch?: boolean;
  disabled: boolean;
  onMove: (action: 'front' | 'back', scope?: 'batch') => void;
}

export function QueueMenu({ target, canMoveWithinBatch, disabled, onMove }: QueueMenuProps) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const batch = target === 'batch';
  const label = batch ? t.batches.reorderBatch : t.batches.reorderJob;
  const move: QueueMenuProps['onMove'] = (action, scope) => {
    setOpen(false);
    onMove(action, scope);
  };

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <Hint text={label}>
        <PopoverTrigger asChild>
          <Button variant="ghost" size="icon-sm" aria-label={label} disabled={disabled}
            className="text-[var(--text-muted)] data-[state=open]:bg-[var(--bg-hover)]">
            <ArrowDownUp className="h-3.5 w-3.5" />
          </Button>
        </PopoverTrigger>
      </Hint>
      <PopoverContent aria-label={label} className="w-max min-w-36 rounded-lg p-1">
        {canMoveWithinBatch && (
          <Button variant="ghost" className="flex h-9 w-full justify-start gap-2"
            disabled={disabled} onClick={() => move('front', 'batch')}>
            <ListStart className="h-3.5 w-3.5" />
            {t.batches.firstInBatch}
          </Button>
        )}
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
      </PopoverContent>
    </Popover>
  );
}
