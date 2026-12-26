import { useState, type ComponentPropsWithRef, type ReactNode } from 'react';
import { Ellipsis, type LucideIcon } from 'lucide-react';
import { cn } from '../../lib/utils';
import { Button } from './button';
import { Popover, PopoverContent, PopoverTrigger } from './popover';
import { Hint } from './tooltip';

interface ActionMenuProps {
  label: string;
  icon?: LucideIcon;
  disabled?: boolean;
  children: (close: () => void) => ReactNode;
}

export function ActionMenu({ label, icon: Icon = Ellipsis, disabled, children }: ActionMenuProps) {
  const [open, setOpen] = useState(false);
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <Hint text={label}>
        <PopoverTrigger asChild>
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-label={label}
            disabled={disabled}
            className="text-[var(--text-muted)] data-[state=open]:bg-[var(--bg-hover)] pointer-coarse:size-10"
          >
            <Icon className="size-4" />
          </Button>
        </PopoverTrigger>
      </Hint>
      <PopoverContent aria-label={label} className="w-max min-w-44 rounded-lg p-1">
        {open && children(() => setOpen(false))}
      </PopoverContent>
    </Popover>
  );
}

type ItemProps = ComponentPropsWithRef<typeof Button> & {
  icon: LucideIcon;
  danger?: boolean;
};

export function ActionMenuItem({ icon: Icon, danger, children, className, ...props }: ItemProps) {
  return (
    <Button
      type="button"
      variant="ghost"
      className={cn(
        'h-auto min-h-8 w-full justify-start gap-2 py-1.5 text-left whitespace-normal pointer-coarse:min-h-10',
        danger && 'text-[var(--danger-text)] hover:text-[var(--danger-text)]',
        className,
      )}
      {...props}
    >
      <Icon className={cn('size-3.5 shrink-0', !danger && 'text-[var(--text-muted)]')} />
      {children}
    </Button>
  );
}

export function ActionSeparator() {
  return <div className="mx-2 my-1 border-t border-[var(--border-hairline)]" />;
}
