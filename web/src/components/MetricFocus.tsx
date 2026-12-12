import { useState } from 'react';
import { ArrowDown, ArrowUp, Check, ChevronDown, Star } from 'lucide-react';
import { useI18n } from '../i18n';
import { cn } from '../lib/utils';
import type { Goal, MetricColumn } from './analytics/metrics';
import { Popover, PopoverContent, PopoverTrigger } from './ui/popover';

interface Focus {
  favorites: string[];
  primary?: { id: string; goal: Goal };
}

export function useMetricFocus(project: string) {
  const key = 'tarmac-metrics:' + project;
  const [focus, setFocus] = useState<Focus>(() => {
    try {
      const saved = JSON.parse(localStorage.getItem(key) ?? 'null');
      if (Array.isArray(saved?.favorites)) {
        const primary = saved.primary;
        return {
          favorites: saved.favorites.filter((id: unknown) => typeof id === 'string'),
          primary: primary?.goal === 'min' || primary?.goal === 'max' ? primary : undefined,
        };
      }
    } catch {
      /* Private browsing may disable storage. */
    }
    return { favorites: [] };
  });
  function save(next: Focus) {
    setFocus(next);
    try {
      localStorage.setItem(key, JSON.stringify(next));
    } catch {
      /* Keep the in-memory choice. */
    }
  }
  return { focus, save };
}

interface Props {
  columns: MetricColumn[];
  focus: Focus;
  save: (next: Focus) => void;
}

export function MetricFocus({ columns, focus, save }: Props) {
  const { t } = useI18n();
  const primary = columns.find((c) => c.id === focus.primary?.id);
  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          className="inline-flex h-7 min-w-0 max-w-full cursor-pointer items-center gap-1.5 rounded-md border border-[var(--border-hairline)] px-2 text-xs hover:bg-[var(--bg-hover)]"
        >
          <span className="shrink-0 text-[var(--text-muted)]">{t.metrics.primary}</span>
          {primary && (
            <span className="truncate font-medium">
              {primary.name} {focus.primary?.goal === 'min' ? '↓' : '↑'}
            </span>
          )}
          <ChevronDown className="size-3 shrink-0" />
        </button>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-72 p-2 text-xs">
        <div className="flex items-center justify-between gap-2 px-1.5 py-1.5">
          <span className="font-medium">{t.metrics.primary}</span>
          {primary && (
            <button
              type="button"
              onClick={() => save({ ...focus, primary: undefined })}
              className="cursor-pointer text-[var(--accent)]"
            >
              {t.metrics.clear}
            </button>
          )}
        </div>
        <p className="mb-2 px-1.5 text-[11px] text-[var(--text-muted)]">{t.metrics.focusHint}</p>
        <div className="max-h-64 overflow-y-auto">
          {columns.map((c) => {
            const chosen = primary?.id === c.id;
            const favorite = focus.favorites.includes(c.id);
            return (
              <div
                key={c.id}
                className={cn(
                  'flex items-center gap-1 rounded-md px-1 py-0.5 hover:bg-[var(--bg-hover)]',
                  chosen && 'bg-[var(--accent-soft)]',
                )}
              >
                <button
                  type="button"
                  aria-label={t.metrics.favorites + ' · ' + c.name}
                  aria-pressed={favorite}
                  onClick={() =>
                    save({
                      ...focus,
                      favorites: favorite
                        ? focus.favorites.filter((id) => id !== c.id)
                        : [...focus.favorites, c.id],
                    })
                  }
                  className="cursor-pointer rounded p-1 text-[var(--text-muted)] hover:text-[var(--text-primary)] aria-pressed:text-[var(--warning-text)]"
                >
                  <Star className={cn('size-3.5', favorite && 'fill-current')} />
                </button>
                <span className="min-w-0 flex-1 truncate" title={c.name}>
                  {c.name}
                </span>
                {chosen && <Check className="size-3.5 text-[var(--accent)]" />}
                {(['min', 'max'] as const).map((goal) => {
                  const Icon = goal === 'min' ? ArrowDown : ArrowUp;
                  const label =
                    c.name + ' · ' + (goal === 'min' ? t.metrics.lower : t.metrics.higher);
                  return (
                    <button
                      key={goal}
                      type="button"
                      aria-pressed={chosen && focus.primary?.goal === goal}
                      title={label}
                      aria-label={label}
                      className={cn(
                        'cursor-pointer rounded p-1.5 hover:bg-[var(--bg-subtle)] aria-pressed:bg-[var(--text-primary)] aria-pressed:text-[var(--bg-surface)]',
                        c.goal !== goal && 'text-[var(--text-muted)]',
                      )}
                      onClick={() => save({ ...focus, primary: { id: c.id, goal } })}
                    >
                      <Icon className="size-3.5" />
                    </button>
                  );
                })}
              </div>
            );
          })}
        </div>
      </PopoverContent>
    </Popover>
  );
}
