import { useI18n } from '../i18n';
import type { Job } from '../types';

export function QueueReasons({ job, compact }: { job: Job; compact?: boolean }) {
  const { t } = useI18n();
  if (job.status !== 'queued' || !job.queue_reasons?.length) return null;
  const labels: Record<string, string> = t.waiting;
  const lines = job.queue_reasons.map(({ code, node, detail }) =>
    [node, labels[code] ?? code, detail].filter(Boolean).join(' · '),
  );
  if (compact) {
    return <span className="truncate text-[var(--warning-text)]">{lines[0]}</span>;
  }
  return (
    <div className="max-h-24 overflow-y-auto rounded-lg bg-[var(--warning-soft)] px-3 py-2 text-xs text-[var(--warning-text)]">
      <p className="font-semibold">{t.waiting.title}</p>
      <ul className="mt-1 space-y-1 break-words">
        {lines.map((line, index) => (
          <li key={index}>{line}</li>
        ))}
      </ul>
    </div>
  );
}
