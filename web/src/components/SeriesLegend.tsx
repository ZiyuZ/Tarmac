import { useLayoutEffect, useState } from 'react';
import { ListFilter } from 'lucide-react';
import { useI18n } from '../i18n';
import { Popover, PopoverContent, PopoverTrigger } from './ui/popover';

interface LegendProps {
  items: { name: string; color: string }[];
  onFocusChange: (name: string | null) => void;
}

// Hover previews a line. Tap, click and keyboard activation all lock the same
// focus without hiding the rest of the data or changing the chart scales.
export function SeriesLegend({ items, onFocusChange }: LegendProps) {
  const { t } = useI18n();
  const [locked, setLocked] = useState<string | null>(null);
  const [preview, setPreview] = useState<string | null>(null);
  const canFocus = items.length > 1;
  const focused = canFocus ? (locked ?? preview) : null;
  const valid = focused === null || items.some((item) => item.name === focused);
  const clear = () => {
    setPreview(null);
    setLocked(null);
  };
  useLayoutEffect(() => {
    if (!valid || !canFocus) {
      setLocked(null);
      setPreview(null);
    }
    onFocusChange(valid ? focused : null);
  }, [valid, focused, canFocus, onFocusChange]);

  return (
    <div
      role="group"
      aria-label={t.metrics.solo}
      onKeyDown={(event) => {
        if (event.key === 'Escape' && focused) {
          event.stopPropagation();
          clear();
        }
      }}
      className="min-w-0 flex-1 text-[11.5px]"
    >
      <div className="flex max-h-36 flex-wrap items-center gap-1 overflow-y-auto">
        {items.map(({ name, color }) => (
          <button
            key={name}
            type="button"
            title={name}
            disabled={!canFocus}
            aria-pressed={locked === name}
            onPointerEnter={(event) => {
              if (event.pointerType === 'mouse') setPreview(name);
            }}
            onPointerLeave={() => setPreview(null)}
            onFocus={(event) => {
              if (event.currentTarget.matches(':focus-visible')) setPreview(name);
            }}
            onBlur={() => setPreview(null)}
            onClick={() => {
              setPreview(null);
              setLocked(locked === name ? null : name);
            }}
            className="inline-flex min-h-7 min-w-0 max-w-full items-center gap-1.5 rounded-md px-2 py-1 font-medium enabled:cursor-pointer enabled:hover:bg-[var(--bg-hover)] aria-pressed:bg-[var(--bg-subtle)] aria-pressed:ring-1 aria-pressed:ring-inset aria-pressed:ring-[var(--border-strong)] pointer-coarse:min-h-10"
          >
            <span
              className="h-[3px] w-3.5 shrink-0 rounded-full"
              style={{ backgroundColor: color }}
            />
            <span
              className={
                focused && focused !== name ? 'truncate text-[var(--text-muted)]' : 'truncate'
              }
            >
              {name}
            </span>
          </button>
        ))}
      </div>
      {canFocus && (
        <div className="grid min-h-7 items-center px-2 text-[11px] text-[var(--text-muted)]">
          <span className="col-start-1 row-start-1" style={{ visibility: locked ? 'hidden' : 'visible' }}>
            {t.metrics.solo}
          </span>
          {locked && (
            <button
              type="button"
              onClick={clear}
              className="col-start-1 row-start-1 cursor-pointer justify-self-start py-1 font-medium text-[var(--accent)]"
            >
              {t.metrics.reset}
            </button>
          )}
        </div>
      )}
    </div>
  );
}

// Editing the set of visible series is separate from inspecting a line.
export function SeriesPicker({
  names,
  selected,
  limit,
  onChange,
}: {
  names: string[];
  selected: string[];
  limit?: number;
  onChange: (names: string[]) => void;
}) {
  const { t } = useI18n();
  if (names.length < 2) return null;
  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          className="inline-flex min-h-8 shrink-0 cursor-pointer items-center gap-1 rounded-md border border-[var(--border-hairline)] px-2 text-xs hover:bg-[var(--bg-hover)]"
        >
          <ListFilter className="size-3.5" />
          {limit ? t.metrics.jobs : t.metrics.series} · {selected.length}/{names.length}
        </button>
      </PopoverTrigger>
      <PopoverContent className="w-64 p-2">
        {limit && (
          <p className="mb-1 p-1 text-[11px] text-[var(--text-muted)]">{t.analytics.pick}</p>
        )}
        <div className="max-h-60 overflow-y-auto">
          {names.map((name) => {
            const checked = selected.includes(name);
            return (
              <label
                key={name}
                className="flex min-h-8 cursor-pointer items-center gap-2 rounded px-2 py-1 text-xs hover:bg-[var(--bg-hover)] has-disabled:opacity-60"
              >
                <input
                  type="checkbox"
                  checked={checked}
                  disabled={checked ? selected.length === 1 : !!limit && selected.length >= limit}
                  onChange={() =>
                    onChange(checked ? selected.filter((s) => s !== name) : [...selected, name])
                  }
                />
                <span className="[overflow-wrap:anywhere]">{name}</span>
              </label>
            );
          })}
        </div>
        <button
          type="button"
          onClick={() => onChange(names.slice(0, limit))}
          className="mt-1 cursor-pointer px-2 py-1 text-xs text-[var(--accent)]"
        >
          {limit && limit < names.length ? t.metrics.restore : t.metrics.reset}
        </button>
      </PopoverContent>
    </Popover>
  );
}
