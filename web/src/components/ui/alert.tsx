import * as React from 'react';
import { cva, type VariantProps } from 'class-variance-authority';
import { cn } from '../../lib/utils';

export const toneClasses = {
  danger: 'border-[var(--danger-border)] bg-[var(--danger-soft)] text-[var(--danger-text)]',
  warning: 'border-[var(--warning-border)] bg-[var(--warning-soft)] text-[var(--warning-text)]',
  success: 'border-[var(--success-border)] bg-[var(--success-soft)] text-[var(--success-text)]',
} as const;

const alertVariants = cva('rounded-lg border px-3 py-2 text-xs', {
  variants: { tone: toneClasses },
  defaultVariants: { tone: 'danger' },
});

export interface AlertProps
  extends React.HTMLAttributes<HTMLDivElement>,
    VariantProps<typeof alertVariants> {}

export function Alert({ className, tone, ...props }: AlertProps) {
  return (
    <div
      role={tone === 'danger' || !tone ? 'alert' : 'status'}
      className={cn(alertVariants({ tone }), className)}
      {...props}
    />
  );
}
