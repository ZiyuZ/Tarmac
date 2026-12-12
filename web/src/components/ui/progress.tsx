import { Hint } from './tooltip';

interface ProgressBarProps {
  label: string;
  percent?: number;
  step?: number;
  message?: string;
  stepLabel: string;
}

export function ProgressBar({ label, percent, step, message, stepLabel }: ProgressBarProps) {
  const value =
    typeof percent === 'number' && Number.isFinite(percent)
      ? Math.min(100, Math.max(0, percent))
      : undefined;
  const position = step === undefined ? undefined : `${stepLabel} ${step}`;
  if (value === undefined && !position && !message) return null;

  return (
    <div className="flex min-w-0 items-center gap-2 text-[11px] tabular-nums text-[var(--text-secondary)]">
      {position && <span className="shrink-0 font-medium">{position}</span>}
      {message && message !== position && (
        <Hint text={message}>
          <span className={value === undefined ? 'truncate' : 'max-w-[38%] truncate'}>
            {message}
          </span>
        </Hint>
      )}
      {value !== undefined && (
        <>
          <div
            role="progressbar"
            aria-label={label}
            aria-valuenow={value}
            className="h-1.5 flex-1 overflow-hidden rounded-full bg-[var(--bg-subtle)] ring-1 ring-inset ring-[var(--border-hairline)]"
          >
            <div
              className="h-full rounded-full bg-zinc-900 motion-safe:transition-[width] motion-safe:duration-300 dark:bg-zinc-100"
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
