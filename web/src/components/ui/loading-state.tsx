import { LoaderCircle } from 'lucide-react';
import { useI18n } from '../../i18n';
import { cn } from '../../lib/utils';

interface LoadingStateProps {
  variant?: 'rows' | 'chart' | 'logs';
  label?: string;
  className?: string;
}

export function LoadingState({ variant = 'rows', label, className }: LoadingStateProps) {
  const { t } = useI18n();
  if (variant === 'logs') {
    return (
      <div role="status" aria-label={label ?? t.app.loading} className={cn('space-y-2.5 p-3', className)}>
        {['w-3/5', 'w-4/5', 'w-1/2', 'w-2/3', 'w-2/5', 'w-3/4'].map((width) => (
          <div key={width} aria-hidden="true" className="flex items-center gap-3">
            <div className="h-2 w-5 rounded bg-[var(--border-hairline)]" />
            <div className={cn('h-2 max-w-lg rounded bg-[var(--border-hairline)]', width)} />
          </div>
        ))}
      </div>
    );
  }
  return (
    <div
      role="status"
      aria-label={label ?? t.app.loading}
      className={cn(
        'min-h-0 w-full overflow-hidden rounded-xl border border-[var(--border-hairline)] bg-[var(--bg-surface)]',
        className,
      )}
    >
      {variant === 'chart' ? (
        <div
          aria-hidden="true"
          className="relative flex h-full min-h-40 items-center justify-center"
        >
          <div className="absolute inset-5 grid grid-rows-4">
            {[0, 1, 2, 3].map((i) => (
              <div key={i} className="border-b border-dashed border-[var(--border-hairline)]" />
            ))}
          </div>
          <div className="relative rounded-full bg-[var(--bg-surface)] p-2">
            <LoaderCircle className="size-5 text-[var(--text-muted)] motion-safe:animate-spin" />
          </div>
        </div>
      ) : (
        <div aria-hidden="true" className="divide-y divide-[var(--border-hairline)]">
          <div className="flex h-12 items-center justify-between gap-4 px-4">
            <div className="h-3 w-28 rounded bg-[var(--border-hairline)]" />
            <div className="h-6 w-16 rounded-md bg-[var(--bg-subtle)]" />
          </div>
          {['w-2/5', 'w-1/3', 'w-1/2', 'w-1/4'].map((width) => (
            <div key={width} className="flex h-11 items-center gap-3 px-4">
              <div className="size-4 rounded bg-[var(--bg-subtle)]" />
              <div className={cn('h-2.5 max-w-xs rounded bg-[var(--bg-hover)]', width)} />
              <div className="ml-auto h-2.5 w-14 rounded bg-[var(--bg-subtle)]" />
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
