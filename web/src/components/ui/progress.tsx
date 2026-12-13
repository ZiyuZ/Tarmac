import { cn } from '../../lib/utils';
import { Hint } from './tooltip';

interface ProgressBarProps {
  jobName: string;
  label?: string;
  percent?: number;
}

export function ProgressBar({ jobName, label, percent }: ProgressBarProps) {
  const value =
    typeof percent === 'number' && Number.isFinite(percent)
      ? Math.min(100, Math.max(0, percent))
      : undefined;
  if (value === undefined && !label) return null;

  return (
    <div className="flex min-w-0 items-center gap-2 text-[11px] tabular-nums text-[var(--text-secondary)]">
      {label && (
        <Hint text={label}>
          <span className={cn('truncate font-medium', value !== undefined && 'max-w-[38%]')}>
            {label}
          </span>
        </Hint>
      )}
      {value !== undefined && (
        <>
          <div
            role="progressbar"
            aria-label={jobName}
            aria-valuenow={value}
            className="h-1.5 flex-1 overflow-hidden rounded-full bg-[var(--bg-subtle)] ring-1 ring-inset ring-[var(--border-hairline)]"
          >
            <div
              className="h-full rounded-full bg-[var(--progress)] motion-safe:transition-[width] motion-safe:duration-300"
              style={{ width: `${value}%` }}
            />
          </div>
          <span className="shrink-0 font-medium text-[var(--text-primary)]">
            {Number(value.toFixed(1))}%
          </span>
        </>
      )}
    </div>
  );
}
