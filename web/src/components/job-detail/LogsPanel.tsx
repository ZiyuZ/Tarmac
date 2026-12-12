import { useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { ChevronDown, ChevronUp, Search } from 'lucide-react';
import { useI18n } from '../../i18n';
import {
  type LogLine,
  displayLine,
  matchesLevel,
  indexMatches,
  lineForMatch,
  logWindow,
  ROW_HEIGHT,
} from '../../logViewer';
import type { Job } from '../../types';
import { Alert } from '../ui/alert';
import { Button } from '../ui/button';
import { Input } from '../ui/input';
import { Switch } from '../ui/switch';

export type LogLevelFilter = 'all' | 'warn' | 'error';

function FormattedLine({ line }: { line: LogLine }) {
  if (typeof line === 'string') return line;
  const tone = matchesLevel(line, 'error')
    ? 'bg-[var(--danger-soft)] text-[var(--danger-text)]'
    : matchesLevel(line, 'warn')
      ? 'bg-[var(--warning-soft)] text-[var(--warning-text)]'
      : line.level === 'DEBUG'
        ? 'text-[var(--text-muted)]'
        : 'bg-[var(--accent-soft)] text-blue-700 dark:text-blue-300';
  return (
    <>
      <span className="text-[var(--text-muted)]">{line.time}</span>
      {'  '}
      <span
        className={`inline-block min-w-14 rounded px-1 text-center text-[10px] font-semibold leading-4 ${tone}`}
      >
        {line.level}
      </span>
      {'  '}
      <span className="text-[var(--text-secondary)]">{line.logger}</span>
      {'  '}
      {line.message}
      {'  '}
      <span className="text-[var(--success-text)]">{line.fields}</span>
    </>
  );
}

interface LogsPanelProps {
  job: Job;
  logLines: LogLine[];
  logError: string;
  levelFilter: LogLevelFilter;
}

function highlight(line: string, pattern: RegExp, activeInLine: number) {
  const parts: ReactNode[] = [];
  let cursor = 0;
  let index = 0;
  for (const match of line.matchAll(pattern)) {
    const active = index++ === activeInLine;
    parts.push(line.slice(cursor, match.index));
    parts.push(
      <mark
        key={match.index}
        aria-current={active || undefined}
        className={active ? 'bg-amber-400 text-zinc-950' : 'bg-amber-300/40 text-inherit'}
      >
        {match[0]}
      </mark>,
    );
    cursor = match.index! + match[0].length;
  }
  parts.push(line.slice(cursor));
  return parts;
}

export function LogsPanel({ job, logLines, logError, levelFilter }: LogsPanelProps) {
  const { t } = useI18n();
  const [autoScroll, setAutoScroll] = useState(true);
  const [query, setQuery] = useState('');
  const [selected, setSelected] = useState(0);
  const [scrollTop, setScrollTop] = useState(0);
  const [height, setHeight] = useState(0);
  const container = useRef<HTMLDivElement>(null);

  const [raw, setRaw] = useState(false);
  const records = useMemo(
    () =>
      levelFilter === 'all' ? logLines : logLines.filter((line) => matchesLevel(line, levelFilter)),
    [logLines, levelFilter],
  );
  const structured = useMemo(() => logLines.some((line) => typeof line !== 'string'), [logLines]);
  const lines = useMemo(() => records.map((line) => displayLine(line, raw)), [records, raw]);

  const matches = useMemo(() => indexMatches(lines, query), [lines, query]);
  const total = matches?.total ?? 0;
  const current = Math.min(selected, total - 1);
  const activeLine = matches && total ? lineForMatch(matches.counts, current) : -1;

  const navigate = (direction: number) => {
    if (!total) return;
    setAutoScroll(false);
    setSelected((current + direction + total) % total);
  };

  // Fixed-height rows keep the DOM bounded. Long terminal lines scroll horizontally.
  const {
    first,
    last,
    top,
    height: pageHeight,
    scale,
  } = logWindow(lines.length, height, scrollTop);

  useLayoutEffect(() => {
    const el = container.current!;
    const observer = new ResizeObserver(([entry]) => setHeight(entry.contentRect.height));
    observer.observe(el);
    return () => observer.disconnect();
  }, []);

  useLayoutEffect(() => {
    const el = container.current!;
    if (autoScroll) {
      el.scrollTop = el.scrollHeight;
      setScrollTop(el.scrollTop);
    }
  }, [lines, height, autoScroll]);

  useLayoutEffect(() => {
    const el = container.current!;
    if (activeLine < 0 || autoScroll) return;
    el.scrollTop = (activeLine * ROW_HEIGHT - (height - ROW_HEIGHT) / 2) / scale;
    setScrollTop(el.scrollTop);
  }, [query, levelFilter, activeLine, current, autoScroll, height]);

  useLayoutEffect(() => {
    const el = container.current!;
    if (activeLine < 0 || autoScroll) return;
    const mark = el.querySelector('mark[aria-current]');
    if (!mark) return;
    const box = el.getBoundingClientRect();
    const target = mark.getBoundingClientRect();
    if (target.right > box.right || target.left < box.left) {
      el.scrollLeft += target.left - box.left - el.clientWidth / 3;
    }
  }, [query, levelFilter, activeLine, current, first, autoScroll]);

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-2">
      {logError && (
        <Alert tone="danger" className="shrink-0">
          {logError}
        </Alert>
      )}
      <div className="flex shrink-0 flex-wrap items-center gap-1">
        <div className="relative flex min-w-24 flex-1 items-center">
          <Search className="pointer-events-none absolute left-2 h-3.5 w-3.5 text-[var(--text-muted)]" />
          <Input
            type="search"
            aria-label={t.logViewer.search}
            placeholder={t.logViewer.search}
            value={query}
            className="pl-7"
            onChange={(event) => {
              setQuery(event.target.value);
              setSelected(0);
              if (event.target.value) setAutoScroll(false);
            }}
            onKeyDown={(event) => {
              if (event.nativeEvent.isComposing) return;
              if (event.key === 'Enter') {
                event.preventDefault();
                navigate(event.shiftKey ? -1 : 1);
              }
              if (event.key === 'Escape') setQuery('');
            }}
          />
        </div>
        {query && (
          <div className="flex items-center">
            <span
              role="status"
              className="px-1 font-mono text-[11px] tabular-nums text-[var(--text-muted)]"
            >
              {current + 1}/{total}
            </span>
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label={t.logViewer.previous}
              title={t.logViewer.previous}
              disabled={!total}
              onClick={() => navigate(-1)}
            >
              <ChevronUp className="h-4 w-4" />
            </Button>
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label={t.logViewer.next}
              title={t.logViewer.next}
              disabled={!total}
              onClick={() => navigate(1)}
            >
              <ChevronDown className="h-4 w-4" />
            </Button>
          </div>
        )}
        {structured && (
          <Button
            size="xs"
            variant={raw ? 'secondary' : 'ghost'}
            aria-pressed={raw}
            onClick={() => {
              setRaw(!raw);
              setSelected(0);
            }}
          >
            {t.logViewer.raw}
          </Button>
        )}
        <label className="ml-auto flex cursor-pointer items-center gap-1.5 pl-1 text-[11px] text-[var(--text-secondary)]">
          {t.logViewer.follow}
          <Switch checked={autoScroll} onCheckedChange={setAutoScroll} />
        </label>
      </div>
      <div
        ref={container}
        tabIndex={0}
        aria-label={t.jobDetail.tabLogs}
        onScroll={(event) => {
          const el = event.currentTarget;
          setScrollTop(el.scrollTop);
          if (
            el.scrollTop < scrollTop &&
            el.scrollHeight - el.scrollTop - el.clientHeight > ROW_HEIGHT
          ) {
            setAutoScroll(false);
          }
        }}
        className="min-h-0 flex-1 overflow-auto rounded-lg border border-[var(--border-hairline)] bg-[var(--log-bg)] p-2 font-mono text-[11.5px] text-[var(--text-primary)] [overflow-anchor:none]"
      >
        {!logLines.length ? (
          <span className="text-[var(--text-muted)]">
            {job.execution_id ? t.jobDetail.waitingLogs : t.jobDetail.notStartedLogs}
          </span>
        ) : !lines.length ? (
          <span className="text-[var(--text-muted)]">{t.jobDetail.noMatchingLogs}</span>
        ) : (
          <div className="relative overflow-y-clip" style={{ height: pageHeight }}>
            <div className="absolute left-0" style={{ top }}>
              {lines.slice(first, last).map((line, i) => {
                const row = first + i;
                return (
                  <div
                    key={row}
                    className="w-max whitespace-pre"
                    style={{ height: ROW_HEIGHT, lineHeight: `${ROW_HEIGHT}px` }}
                  >
                    {matches && matches.counts[row + 1] > matches.counts[row] ? (
                      highlight(line, matches.pattern, current - matches.counts[row])
                    ) : raw ? (
                      line
                    ) : (
                      <FormattedLine line={records[row]} />
                    )}
                  </div>
                );
              })}
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
