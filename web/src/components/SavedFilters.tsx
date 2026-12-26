import { Hint } from './ui/tooltip';
import { useState } from 'react';
import { Bookmark, Trash2 } from 'lucide-react';
import type { SavedFilter as Filter } from '../types';
import { interpolate, useI18n } from '../i18n';
import { Button } from './ui/button';
import { Popover, PopoverContent, PopoverTrigger } from './ui/popover';

const STORAGE_KEY = 'tarmac-saved-filters';

function loadFilters(): Filter[] {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    const parsed = raw ? JSON.parse(raw) : [];
    return Array.isArray(parsed) ? (parsed as Filter[]) : [];
  } catch {
    return [];
  }
}

export function SavedFilters({
  current,
  apply,
}: {
  current: Filter;
  apply: (filter: Filter) => void;
}) {
  const { t } = useI18n();
  const [filters, setFilters] = useState<Filter[]>(loadFilters);
  const [open, setOpen] = useState(false);
  const exists = filters.some(
    (f) => f.search === current.search && f.tab === current.tab && f.status === current.status,
  );
  const write = (next: Filter[]) => {
    setFilters(next);
    try {
      localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
    } catch {
      /* ignore */
    }
  };
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <Hint text={t.jobActions.saved}>
        <PopoverTrigger asChild>
          <Button variant="ghost" size="icon-sm" aria-label={t.jobActions.saved}>
            <Bookmark className={`h-3.5 w-3.5 ${exists ? 'fill-current' : ''}`} />
          </Button>
        </PopoverTrigger>
      </Hint>
      <PopoverContent className="w-[min(19rem,90vw)] space-y-2">
        <p className="text-xs font-medium">{t.jobActions.saved}</p>
        <p className="text-[11px] text-[var(--text-muted)]">{t.jobActions.saveHint}</p>
        <Button
          size="sm"
          variant="outline"
          className="w-full"
          disabled={exists}
          onClick={() => write([current, ...filters])}
        >
          {exists ? t.jobActions.stored : t.jobActions.save}
        </Button>
        {filters.length > 0 && (
          <ul className="max-h-48 overflow-auto">
            {filters.map((f, i) => {
              const label = [
                t.batches[f.tab],
                f.status === 'all' ? t.batches.allJobs : t.status[f.status],
                f.search,
              ]
                .filter(Boolean)
                .join(' · ');
              return (
                <li className="flex items-center" key={i}>
                  <Hint text={label}>
                    <Button
                      variant="ghost"
                      size="sm"
                      className="min-w-0 flex-1 justify-start"
                      onClick={() => {
                        apply(f);
                        setOpen(false);
                      }}
                    >
                      <span className="truncate">{label}</span>
                    </Button>
                  </Hint>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    aria-label={interpolate(t.jobActions.remove, { label })}
                    onClick={() => write(filters.filter((item) => item !== f))}
                  >
                    <Trash2 className="h-3 w-3" />
                  </Button>
                </li>
              );
            })}
          </ul>
        )}
      </PopoverContent>
    </Popover>
  );
}
