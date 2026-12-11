import { useI18n } from '../../i18n';
import type { JobMetric } from '../../types';
import { formatTimestamp } from '../../utils';

export function MessagesPanel({ messageEntries }: { messageEntries: JobMetric[] }) {
  const { t } = useI18n();
  return (
          <div className="min-h-0 flex-1 space-y-4 overflow-y-auto pr-1">
            {/* Latest message card */}
            {(() => {
              const latest = messageEntries[0];
              const hasPercent =
                typeof latest.percent === 'number' && Number.isFinite(latest.percent);
              return (
                <div className="rounded-lg border border-[var(--border-hairline)] border-l-2 border-l-[var(--accent)] bg-[var(--bg-subtle)]/40 px-4 py-3">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <span className="inline-flex items-center rounded-md bg-[var(--accent-soft)] px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wide text-[var(--accent)]">
                      {t.jobDetail.latestMessage}
                    </span>
                    <div className="flex flex-wrap items-center gap-2.5 font-mono text-[11px] tabular-nums text-[var(--text-muted)]">
                      {latest.step !== undefined && (
                        <span className="text-[var(--text-secondary)]">
                          {t.batches.step} {latest.step}
                        </span>
                      )}
                      {hasPercent && (
                        <span className="text-[var(--text-secondary)]">
                          {Math.min(100, Math.max(0, latest.percent!)).toFixed(1)}%
                        </span>
                      )}
                      <span>{formatTimestamp(latest.created_at)}</span>
                    </div>
                  </div>
                  <p className="mt-2 whitespace-pre-wrap break-words text-xs font-medium leading-relaxed text-[var(--text-primary)]">
                    {latest.message}
                  </p>
                </div>
              );
            })()}

            {/* Earlier messages timeline */}
            {messageEntries.length > 1 && (
              <div className="space-y-2.5">
                <div className="text-[11px] font-semibold uppercase tracking-wider text-[var(--text-muted)]">
                  {t.jobDetail.earlierMessages}
                </div>
                <div className="ml-1.5 space-y-3 border-l border-[var(--border-hairline)] pl-4">
                  {messageEntries.slice(1).map((entry) => (
                    <div key={entry.id} className="relative space-y-1">
                      <span
                        aria-hidden="true"
                        className="absolute -left-[20.5px] top-1.5 h-2 w-2 rounded-full border border-[var(--border-strong)] bg-[var(--bg-surface)]"
                      />
                      <div className="flex flex-wrap items-center gap-2 font-mono text-[11px] tabular-nums text-[var(--text-muted)]">
                        <span>{formatTimestamp(entry.created_at)}</span>
                        {entry.step !== undefined && (
                          <span className="rounded bg-[var(--bg-subtle)] px-1.5 py-0.5 text-[10px] text-[var(--text-secondary)]">
                            {t.batches.step} {entry.step}
                          </span>
                        )}
                      </div>
                      <p className="whitespace-pre-wrap break-words text-xs leading-relaxed text-[var(--text-secondary)]">
                        {entry.message}
                      </p>
                    </div>
                  ))}
                </div>
              </div>
            )}
          </div>
  );
}
