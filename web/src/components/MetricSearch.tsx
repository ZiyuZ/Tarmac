import { Search, X } from 'lucide-react';
import { useI18n } from '../i18n';
import { Input } from './ui/input';
import { Button } from './ui/button';

export function MetricSearch({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const { t } = useI18n();
  return (
    <div className="relative w-full max-w-md shrink-0">
      <Search className="pointer-events-none absolute left-2.5 top-2.5 size-3 text-[var(--text-muted)]" />
      <Input
        className="px-8"
        aria-label={t.metrics.search}
        placeholder={t.metrics.search}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === 'Escape' && value && !e.nativeEvent.isComposing) {
            e.preventDefault();
            e.stopPropagation();
            onChange('');
          }
        }}
      />
      {value && (
        <Button variant="ghost" size="icon" className="absolute right-0 top-0 size-8"
          aria-label={t.batches.clearSearch} onClick={() => onChange('')}>
          <X className="size-3.5" />
        </Button>
      )}
    </div>
  );
}

export function NoMatchingMetrics() {
  const { t } = useI18n();
  return <p role="status" className="py-6 text-center text-xs text-[var(--text-muted)]">{t.metrics.noMatches}</p>;
}
