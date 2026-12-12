import * as React from 'react';
import { createPortal } from 'react-dom';
import { Tooltip, TooltipContent, TooltipTrigger } from './tooltip';
import { cn } from '../../lib/utils';

export const Table = React.forwardRef<HTMLTableElement, React.HTMLAttributes<HTMLTableElement>>(
  ({ className, ...props }, ref) => (
    <table
      ref={ref}
      className={cn('w-full border-collapse text-left text-xs tabular-nums', className)}
      {...props}
    />
  ),
);
Table.displayName = 'Table';

export const TableHeader = React.forwardRef<
  HTMLTableSectionElement,
  React.HTMLAttributes<HTMLTableSectionElement>
>(({ className, ...props }, ref) => (
  <thead
    ref={ref}
    className={cn(
      'sticky top-0 border-b border-[var(--border-hairline)] bg-[var(--bg-subtle)] text-[11px] font-medium text-[var(--text-secondary)]',
      className,
    )}
    {...props}
  />
));
TableHeader.displayName = 'TableHeader';

export const TableBody = React.forwardRef<
  HTMLTableSectionElement,
  React.HTMLAttributes<HTMLTableSectionElement>
>(({ className, ...props }, ref) => (
  <tbody
    ref={ref}
    className={cn('divide-y divide-[var(--border-hairline)]', className)}
    {...props}
  />
));
TableBody.displayName = 'TableBody';

// Large metric tables share a single tooltip, anchored inside the active cell.
export function MetricTableBody({
  children,
  className,
}: {
  children: React.ReactNode;
  className?: string;
}) {
  const [cell, setCell] = React.useState<HTMLTableCellElement | null>(null);
  const timer = React.useRef(0);
  function clear() {
    window.clearTimeout(timer.current);
    setCell(null);
  }
  React.useEffect(() => () => window.clearTimeout(timer.current), []);
  return (
    <TableBody
      className={cn('[&_td[aria-label]]:relative', className)}
      onPointerOver={(event) => {
        if (event.pointerType === 'touch') return;
        const target = (event.target as Element).closest<HTMLTableCellElement>('td[aria-label]');
        if (target && target === cell) return;
        clear();
        if (target) timer.current = window.setTimeout(() => setCell(target), 250);
      }}
      onPointerLeave={clear}
    >
      {children}
      {cell?.isConnected &&
        cell.ariaLabel &&
        createPortal(
          <Tooltip defaultOpen>
            <TooltipTrigger asChild>
              <span aria-hidden className="pointer-events-none absolute inset-0" />
            </TooltipTrigger>
            <TooltipContent style={{ pointerEvents: 'none' }}>{cell.ariaLabel}</TooltipContent>
          </Tooltip>,
          cell,
        )}
    </TableBody>
  );
}

export const TableRow = React.forwardRef<
  HTMLTableRowElement,
  React.HTMLAttributes<HTMLTableRowElement>
>(({ className, ...props }, ref) => (
  <tr
    ref={ref}
    className={cn('transition-colors hover:bg-[var(--bg-hover)]/50', className)}
    {...props}
  />
));
TableRow.displayName = 'TableRow';

export const TableHead = React.forwardRef<
  HTMLTableCellElement,
  React.ThHTMLAttributes<HTMLTableCellElement>
>(({ className, ...props }, ref) => (
  <th ref={ref} className={cn('px-3 py-2 font-medium', className)} {...props} />
));
TableHead.displayName = 'TableHead';

export const TableCell = React.forwardRef<
  HTMLTableCellElement,
  React.TdHTMLAttributes<HTMLTableCellElement>
>(({ className, ...props }, ref) => (
  <td ref={ref} className={cn('px-3 py-1.5', className)} {...props} />
));
TableCell.displayName = 'TableCell';
