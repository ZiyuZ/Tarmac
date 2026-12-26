import { useCallback, useSyncExternalStore } from 'react';
import { Hint } from './ui/tooltip';
import type { MetricFocusPrefs as Focus } from '../types';
import { ArrowDown, ArrowUp, Check, ChevronDown, Star, Target } from 'lucide-react';
import { useI18n } from '../i18n';
import { cn } from '../lib/utils';
import type { MetricColumn } from './analytics/metrics';
import { Popover, PopoverContent, PopoverTrigger } from './ui/popover';

const STORAGE_KEY = 'tarmac-metric-focus';
const empty: Focus = { favorites: [] };

function loadProjects(): Record<string, Focus> {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    const parsed = raw ? JSON.parse(raw) : {};
    return parsed && typeof parsed === 'object' ? (parsed as Record<string, Focus>) : {};
  } catch {
    return {};
  }
}

let projectMap: Record<string, Focus> = loadProjects();
const listeners = new Set<() => void>();

function subscribe(cb: () => void) {
  listeners.add(cb);
  return () => {
    listeners.delete(cb);
  };
}

export function useMetricFocus(project: string) {
  const projects = useSyncExternalStore(subscribe, () => projectMap);
  const focus = Object.hasOwn(projects, project) ? projects[project] : empty;
  const save = useCallback(
    (next: Focus) => {
      projectMap = { ...projectMap, [project]: next };
      try {
        localStorage.setItem(STORAGE_KEY, JSON.stringify(projectMap));
      } catch {
        /* ignore */
      }
      listeners.forEach((cb) => cb());
    },
    [project],
  );
  return { focus, save, canEdit: true };
}

interface Props {
  columns: MetricColumn[];
  focus: Focus;
  canEdit: boolean;
  save: (next: Focus) => void;
}

export function MetricFocus({ columns, focus, save, canEdit }: Props) {
  const { t } = useI18n();
  const primary = columns.find((c) => c.id === focus.primary?.id);
  return (
    <Popover>
      <Hint text={primary ? t.metrics.primary + ' · ' + primary.name : t.metrics.primary}>
        <PopoverTrigger asChild>
          <button
            type="button"
            aria-label={t.metrics.primary}
            disabled={!canEdit}
            className="flex h-7 min-w-7 max-w-36 cursor-pointer items-center justify-center gap-1 rounded-md px-1.5 text-xs text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] disabled:opacity-50"
          >
            <Target className={cn('size-3.5 shrink-0', primary && 'text-[var(--accent)]')} />
            <span className="hidden truncate @min-[620px]:block">
              {primary
                ? primary.name + (focus.primary?.goal === 'min' ? ' ↓' : ' ↑')
                : t.metrics.primary}
            </span>
            <ChevronDown className="hidden size-3 shrink-0 @min-[620px]:block" />
          </button>
        </PopoverTrigger>
      </Hint>
      <PopoverContent align="end" className="w-72 p-2 text-xs">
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
                <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">{c.name}</span>
                {chosen && <Check className="size-3.5 text-[var(--accent)]" />}
                {(['min', 'max'] as const).map((goal) => {
                  const Icon = goal === 'min' ? ArrowDown : ArrowUp;
                  const label =
                    c.name + ' · ' + (goal === 'min' ? t.metrics.lower : t.metrics.higher);
                  return (
                    <Hint key={goal} text={label}>
                      <button
                        type="button"
                        aria-pressed={chosen && focus.primary?.goal === goal}
                        aria-label={label}
                        className={cn(
                          'cursor-pointer rounded p-1.5 hover:bg-[var(--bg-subtle)] aria-pressed:bg-[var(--accent-soft)] aria-pressed:text-[var(--accent)]',
                          c.goal !== goal && 'text-[var(--text-muted)]',
                        )}
                        onClick={() => save({ ...focus, primary: { id: c.id, goal } })}
                      >
                        <Icon className="size-3.5" />
                      </button>
                    </Hint>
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
