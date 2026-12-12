import { interpolate, useI18n } from '../../i18n';
import type { Job, JobAttempt } from '../../types';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../ui/select';

interface Props {
  job: Job;
  history: JobAttempt[];
  selected?: number;
  onChange: (attempt?: number) => void;
}

export function AttemptPicker({ job, history, selected, onChange }: Props) {
  const { t } = useI18n();
  const previous = history.filter((a) => !job.execution_id || a.attempt < job.attempt);
  if (!previous.length) return null;
  const label = (n: number) => interpolate(t.logViewer.attempt, { n });
  return (
    <Select
      value={String(selected ?? 'current')}
      onValueChange={(value) => onChange(value === 'current' ? undefined : Number(value))}
    >
      <SelectTrigger aria-label={t.logViewer.history} className="h-7 w-auto max-w-48 px-2">
        <SelectValue>
          {selected ? label(selected) : job.execution_id ? label(job.attempt) : t.logViewer.current}
        </SelectValue>
      </SelectTrigger>
      <SelectContent>
        <SelectItem value="current">
          {job.execution_id ? label(job.attempt) : t.logViewer.current} · {t.status[job.status]}
        </SelectItem>
        {previous.map((a) => (
          <SelectItem key={a.attempt} value={String(a.attempt)}>
            {label(a.attempt)}
            {a.status && ' · ' + t.status[a.status]}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
