import { cn } from '../../lib/utils';

interface ProgressBarProps {
  percent?: number;
  step?: number;
  message?: string;
  stepLabel?: string;
  className?: string;
  barClassName?: string;
}

export function ProgressBar({
  percent,
  step,
  message,
  stepLabel = 'step',
  className,
  barClassName,
}: ProgressBarProps) {
  const hasPercent = typeof percent === 'number' && Number.isFinite(percent);
  const clamped = hasPercent ? Math.min(100, Math.max(0, percent)) : 0;

  if (!hasPercent && step === undefined && !message) {
    return null;
  }

  return (
    <div className={cn('space-y-1', className)}>
      {hasPercent && (
        <div className="flex items-center gap-2.5">
          <div
            className={cn(
              'h-1.5 flex-1 overflow-hidden rounded-full bg-[var(--bg-subtle)] ring-1 ring-inset ring-[var(--border-hairline)]',
              barClassName,
            )}
          >
            <div
              className="h-full rounded-full bg-zinc-900 transition-all duration-300 ease-out dark:bg-zinc-100"
              style={{ width: `${clamped}%` }}
            />
          </div>
          <span className="shrink-0 tabular-nums font-mono text-[11px] font-medium text-[var(--text-primary)]">
            {clamped.toFixed(1)}%
          </span>
        </div>
      )}
      {(step !== undefined || message) && (
        <div className="flex flex-wrap items-center gap-2 text-[11px] text-[var(--text-muted)]">
          {step !== undefined && (
            <span className="tabular-nums font-mono text-[var(--text-secondary)]">
              {stepLabel} {step}
            </span>
          )}
          {message && (
            <span className="truncate font-mono text-[11px] text-[var(--text-secondary)]">
              {message}
            </span>
          )}
        </div>
      )}
    </div>
  );
}

export function InlineProgress({
  percent,
  className,
}: {
  percent?: number;
  className?: string;
}) {
  if (typeof percent !== 'number' || !Number.isFinite(percent)) {
    return null;
  }
  const clamped = Math.min(100, Math.max(0, percent));
  return (
    <span className={cn('inline-flex items-center gap-1.5', className)}>
      <span className="h-1 w-20 overflow-hidden rounded-full bg-[var(--bg-subtle)] ring-1 ring-inset ring-[var(--border-hairline)]">
        <span
          className="block h-full rounded-full bg-zinc-700 transition-all duration-300 dark:bg-zinc-300"
          style={{ width: `${clamped}%` }}
        />
      </span>
      <span className="tabular-nums font-mono text-[10px] text-[var(--text-muted)]">
        {clamped.toFixed(0)}%
      </span>
    </span>
  );
}
