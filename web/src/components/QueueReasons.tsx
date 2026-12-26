import { useI18n } from '../i18n';
import type { Job } from '../types';
import { queueWarnings } from './analytics/queue';

export function QueueReasons({ job }: { job: Job }) {
  const { t } = useI18n();
  const lines = queueWarnings(job, t.waiting, true);
  if (!lines.length) return null;
  return (
    <ul className={`max-h-24 space-y-1 overflow-y-auto text-xs [overflow-wrap:anywhere] ${queueWarnings(job, t.waiting).length ? 'text-[var(--warning-text)]' : 'text-[var(--text-secondary)]'}`}>
      {lines.map((line) => <li key={line}>{line}</li>)}
    </ul>
  );
}
