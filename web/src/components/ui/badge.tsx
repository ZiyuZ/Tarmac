import * as React from 'react';
import { cva, type VariantProps } from 'class-variance-authority';
import { cn } from '../../lib/utils';

const badgeVariants = cva(
  'inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-[11px] font-medium tracking-tight transition-colors whitespace-nowrap',
  {
    variants: {
      variant: {
        default:
          'border-[var(--border-hairline)] bg-[var(--bg-subtle)] text-[var(--text-secondary)]',
        success:
          'border-emerald-500/25 bg-emerald-500/10 text-[var(--success-text)]',
        info: 'border-blue-500/25 bg-blue-500/10 text-blue-700 dark:text-blue-300',
        sky: 'border-sky-500/25 bg-sky-500/10 text-sky-700 dark:text-sky-300',
        indigo:
          'border-indigo-500/25 bg-indigo-500/10 text-indigo-700 dark:text-indigo-300',
        warning:
          'border-[var(--warning-border)] bg-[var(--warning-soft)] text-[var(--warning-text)]',
        destructive:
          'border-[var(--danger-border)] bg-[var(--danger-soft)] text-[var(--danger-text)]',
        muted:
          'border-zinc-500/25 bg-zinc-500/10 text-zinc-600 dark:text-zinc-400',
      },
    },
    defaultVariants: {
      variant: 'default',
    },
  },
);

export interface BadgeProps
  extends React.HTMLAttributes<HTMLSpanElement>,
    VariantProps<typeof badgeVariants> {}

export function Badge({ className, variant, ...props }: BadgeProps) {
  return <span className={cn(badgeVariants({ variant }), className)} {...props} />;
}
