import { useId, useState, type ReactElement } from 'react';
import { cn } from '../../lib/utils';
import { ConfirmQuestion } from './ConfirmQuestion';
import { Button } from './button';
import { Popover, PopoverContent, PopoverTrigger } from './popover';
import { Hint } from './tooltip';

interface ConfirmPopoverProps {
  children: ReactElement;
  hint?: string;
  question: string;
  name: string;
  dismissLabel: string;
  confirmLabel: string;
  onConfirm: () => void;
}

const actionStyle = 'h-9 rounded-none border-0 px-1 text-[13px] focus-visible:ring-inset pointer-coarse:h-11';

export function ConfirmPopover({
  children, hint, question, name, dismissLabel, confirmLabel, onConfirm,
}: ConfirmPopoverProps) {
  const [open, setOpen] = useState(false);
  const id = useId();

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <Hint text={hint}>
        <PopoverTrigger asChild>{children}</PopoverTrigger>
      </Hint>
      <PopoverContent aria-labelledby={id} className="w-60 p-0">
        <p
          id={id}
          className="px-4 py-3.5 text-center text-[13px] leading-6 font-medium text-balance pointer-coarse:text-sm"
        >
          <ConfirmQuestion template={question} name={name} />
        </p>
        {/* Radix focuses the first button on open. Keep dismissal first. */}
        <div className="grid grid-cols-[1fr_auto_1fr] items-center border-t border-[var(--border-hairline)]">
          <Button type="button" variant="ghost" className={actionStyle} onClick={() => setOpen(false)}>
            {dismissLabel}
          </Button>
          <span aria-hidden className="h-5 w-px bg-[var(--border-hairline)]" />
          <Button
            type="button"
            variant="ghost"
            className={cn(actionStyle, 'text-[var(--danger-text)] hover:bg-[var(--danger-soft)] hover:text-[var(--danger-text)]')}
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
