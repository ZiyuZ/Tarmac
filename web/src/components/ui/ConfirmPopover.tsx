import { useId, useState, type ReactElement } from 'react';
import { AlertTriangle } from 'lucide-react';
import { Button } from './button';
import { Popover, PopoverContent, PopoverTrigger } from './popover';
import { Hint } from './tooltip';

interface ConfirmPopoverProps {
  children: ReactElement;
  hint?: string;
  title: string;
  target: string;
  dismissLabel: string;
  confirmLabel: string;
  onConfirm: () => void;
}

export function ConfirmPopover({
  children, hint, title, target, dismissLabel, confirmLabel, onConfirm,
}: ConfirmPopoverProps) {
  const [open, setOpen] = useState(false);
  const id = useId();

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <Hint text={hint}>
        <PopoverTrigger asChild>{children}</PopoverTrigger>
      </Hint>
      <PopoverContent
        aria-labelledby={id}
        aria-describedby={id + '-target'}
        className="w-64 space-y-2.5"
      >
        <div className="space-y-1">
          <h3 id={id} className="flex items-center gap-1.5 text-sm font-semibold">
            <AlertTriangle aria-hidden className="size-4 text-[var(--danger-text)]" />
            {title}
          </h3>
          <p id={id + '-target'} className="max-h-24 overflow-y-auto text-xs text-[var(--text-secondary)] [overflow-wrap:anywhere]">
            {target}
          </p>
        </div>
        {/* Radix focuses the first button on open. Keep dismissal first. */}
        <div className="flex justify-end gap-2">
          <Button type="button" variant="outline" className="pointer-coarse:h-11" onClick={() => setOpen(false)}>
            {dismissLabel}
          </Button>
          <Button
            type="button"
            variant="destructive"
            className="pointer-coarse:h-11"
            onClick={() => {
              setOpen(false);
              onConfirm();
            }}
          >
            {confirmLabel}
          </Button>
        </div>
      </PopoverContent>
    </Popover>
  );
}
