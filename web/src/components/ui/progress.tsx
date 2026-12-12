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
            {Number(clamped.toFixed(1))}%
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
