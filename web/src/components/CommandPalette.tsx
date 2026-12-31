import { useArchive } from '../hooks/useArchive';
import { Hint } from './ui/tooltip';
import { useEffect, useId, useRef, useState } from 'react';
import { Command, Search } from 'lucide-react';
import { useI18n } from '../i18n';
import type { Job } from '../types';
import { Button } from './ui/button';
import {
  Dialog,
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from './ui/dialog';
import { Input } from './ui/input';

interface Action {
  label: string;
  hint?: string;
  run: () => void;
}

interface Props {
  jobs: Job[];
  actions: Action[];
  openJob: (id: string) => void;
  create: () => void;
  search: () => void;
}

export function CommandPalette({ jobs, actions, openJob, create, search }: Props) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [active, setActive] = useState(0);
  const listId = useId();
  const afterClose = useRef<(() => void) | null>(null);

  useEffect(() => {
    function handle(e: KeyboardEvent) {
      if (
        e.defaultPrevented ||
        e.isComposing ||
        e.repeat ||
        document.querySelector(
          '[role="dialog"][data-state="open"], [role="listbox"][data-state="open"]',
        )
      )
        return;
      if ((e.metaKey || e.ctrlKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setOpen(true);
        return;
      }
      if (
        e.target instanceof HTMLElement &&
        (e.target.isContentEditable || e.target.closest('input,textarea,select,[role="textbox"]'))
      )
        return;
      if (e.metaKey || e.ctrlKey || e.shiftKey) return;
      if (e.key === '/' && !e.altKey) {
        e.preventDefault();
        search();
      } else if (e.altKey && e.code === 'KeyN') {
        e.preventDefault();
        create();
      }
    }
    window.addEventListener('keydown', handle);
    return () => window.removeEventListener('keydown', handle);
  }, [create, search]);

  const q = query.trim().toLowerCase();
  const results: Action[] = [
    { label: t.batches.newJob, hint: 'Alt N', run: create },
    { label: t.batches.filterPlaceholder, hint: '/', run: search },
    ...actions,
  ].filter((a) => a.label.toLowerCase().includes(q));
  const activeMatches = [];
  if (open) {
    for (const job of jobs) {
      if (results.length + activeMatches.length >= 40) break;
      if (!q || [job.name, job.batch_id, job.id].some(s => s.toLowerCase().includes(q))) activeMatches.push(job);
    }
  }
  const archive = useArchive('palette', open && results.length + activeMatches.length < 40, new URLSearchParams({ q }).toString());
  // Radix retains the dialog during its exit animation. Keep its rows until unmount.
  for (const job of [...activeMatches.slice(0, 40), ...(archive.loading || archive.error ? [] : archive.rows)]) {
    if (results.length >= 40) break;
    results.push({
      label: job.name,
      hint: job.batch_id + ' · ' + job.id,
      run: () => openJob(job.id),
    });
  }
  const index = Math.max(0, Math.min(active, results.length - 1));
  function select(action: Action) {
    afterClose.current = action.run;
    setOpen(false);
  }
  useEffect(() => {
    if (open) document.getElementById(`${listId}-${index}`)?.scrollIntoView({ block: 'nearest' });
  }, [index, listId, open, query]);
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <Hint text={t.jobActions.commands + ' (Ctrl/⌘ K)'}>
        <DialogTrigger asChild>
          <Button
            variant="ghost"
            size="icon"
            aria-label={t.jobActions.commands}
            aria-keyshortcuts="Control+k Meta+k"
          >
            <Command className="h-3.5 w-3.5" />
          </Button>
        </DialogTrigger>
      </Hint>
      <DialogContent
        className="max-w-lg"
        onCloseAutoFocus={(e) => {
          const next = afterClose.current;
          afterClose.current = null;
          setQuery('');
          setActive(0);
          if (next) {
            e.preventDefault();
            next();
          }
        }}
      >
        <DialogHeader>
          <DialogTitle>{t.jobActions.commands} · Ctrl / ⌘ K</DialogTitle>
          <DialogDescription className="sr-only">{t.jobActions.commandHint}</DialogDescription>
          <div className="relative pt-2">
            <Search className="absolute left-2 top-4 h-4 w-4 text-[var(--text-muted)]" />
            <Input
              role="combobox"
              aria-label={t.jobActions.commandSearch}
              aria-expanded={open}
              aria-controls={listId}
              aria-activedescendant={results[index] ? `${listId}-${index}` : undefined}
              autoFocus
              className="pl-8"
              value={query}
              placeholder={t.jobActions.commandSearch}
              onChange={(e) => {
                setQuery(e.target.value);
                setActive(0);
              }}
              onKeyDown={(e) => {
                if (e.nativeEvent.isComposing || !results.length) return;
                if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
                  e.preventDefault();
                  setActive(
                    (index + (e.key === 'ArrowDown' ? 1 : -1) + results.length) % results.length,
                  );
                } else if (e.key === 'Enter') {
                  e.preventDefault();
                  select(results[index]);
                }
              }}
            />
          </div>
        </DialogHeader>
        <DialogBody className="max-h-[50dvh] p-2">
          <div id={listId} role="listbox" aria-label={t.jobActions.commands}>
            {results.map((item, i) => (
              <button
                key={i}
                id={`${listId}-${i}`}
                type="button"
                tabIndex={-1}
                role="option"
                aria-selected={index === i}
                onClick={() => select(item)}
                className="flex w-full cursor-pointer justify-between gap-2 rounded-md px-3 py-2 text-left text-xs hover:bg-[var(--bg-hover)] aria-selected:bg-[var(--accent-soft)]"
              >
                <span className="truncate">{item.label}</span>
                <span className="max-w-[55%] truncate font-mono text-[11px] text-[var(--text-muted)]">
                  {item.hint}
                </span>
              </button>
            ))}
          </div>
          {archive.error && <p className="p-3 text-xs text-[var(--danger-text)]" role="alert">{archive.error}</p>}
          {!results.length && !archive.error && <p className="p-3 text-xs">{archive.loading ? t.app.loading : t.jobActions.noResults}</p>}
        </DialogBody>
      </DialogContent>
    </Dialog>
  );
}
