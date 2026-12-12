import { useLayoutEffect, useMemo, useRef, useState } from 'react';
import { ChevronDown, ChevronUp, Search, Terminal } from 'lucide-react';
import { useI18n } from '../../i18n';
import {
  type LogSnapshot,
  type LogFilter,
  filterLogs,
  indexMatches,
  lineForMatch,
  logWindow,
  ROW_HEIGHT,
} from '../../logViewer';
import type { Job } from '../../types';
import { isTerminalStatus } from '../../utils';
import { Alert } from '../ui/alert';
import { LoadingState } from '../ui/loading-state';
import { Button } from '../ui/button';
import { Input } from '../ui/input';
import { Switch } from '../ui/switch';
import { LogRow } from './LogRow';
import { LogFilters } from './LogFilters';

interface LogsPanelProps {
  job: Job;
  loading: boolean;
  logs: LogSnapshot;
  logError: string;
  filter: LogFilter;
  onFilter: (filter: LogFilter) => void;
}

export function LogsPanel({ job, loading, logs, logError, filter, onFilter }: LogsPanelProps) {
  const { t } = useI18n();
  const [autoScroll, setAutoScroll] = useState(true);
  const [query, setQuery] = useState('');
  const [selected, setSelected] = useState(0);
  const [scrollTop, setScrollTop] = useState(0);
  const [height, setHeight] = useState(0);
  const container = useRef<HTMLDivElement>(null);

  const [raw, setRaw] = useState(false);
  const { lines: logLines, options } = logs;
  const records = useMemo(() => filterLogs(logLines, filter), [logLines, filter]);
  const matches = useMemo(
    () => indexMatches(records, query, raw),
    [records, raw, query],
  );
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
  } = logWindow(records.length, height, scrollTop);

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
  }, [records, height, autoScroll]);

  useLayoutEffect(() => {
    const el = container.current!;
    if (activeLine < 0 || autoScroll) return;
    el.scrollTop = (activeLine * ROW_HEIGHT - (height - ROW_HEIGHT) / 2) / scale;
    setScrollTop(el.scrollTop);
  }, [query, filter, raw, activeLine, current, autoScroll, height]);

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
  }, [query, filter, raw, activeLine, current, first, autoScroll]);

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-2">
      {logError && (
        <Alert tone="danger" className="shrink-0">
          {logError}
        </Alert>
      )}
      <div className="flex shrink-0 flex-wrap items-center gap-1">
        <LogFilters
          filter={filter}
          options={options}
          onChange={(next) => {
            setSelected(0);
            onFilter(next);
          }}
        />
        <div className="flex min-w-36 flex-1 items-center @max-[520px]:order-last @max-[520px]:basis-full">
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
        </div>
        {options.loggers.length > 0 && (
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
        className="min-h-0 flex-1 overflow-auto rounded-lg border border-[var(--border-hairline)] bg-[var(--log-bg)] py-1 font-mono text-[11.5px] text-[var(--text-primary)] [overflow-anchor:none]"
      >
        {loading ? (
          <LoadingState variant="logs" />
        ) : !records.length ? (
          !logError && (
            <div className="flex h-full min-h-20 flex-col items-center justify-center gap-2 text-center font-sans text-xs text-[var(--text-muted)]">
              <Terminal className="size-5" aria-hidden="true" />
              {logLines.length
                ? t.jobDetail.noMatchingLogs
                : isTerminalStatus(job.status)
                  ? t.jobDetail.emptyLogs
                  : job.execution_id
                    ? t.jobDetail.waitingLogs
                    : t.jobDetail.notStartedLogs}
            </div>
          )
        ) : (
          <div className="relative overflow-y-clip" style={{ height: pageHeight }}>
            <div className="absolute left-0 min-w-full" style={{ top }}>
              {records.slice(first, last).map((line, i) => {
                const row = first + i;
                const matched = matches && matches.counts[row + 1] > matches.counts[row];
                return (
                  <LogRow
                    key={row}
                    line={line}
                    raw={raw}
                    pattern={matched ? matches.pattern : undefined}
                    activeMatch={matched ? current - matches.counts[row] : -1}
                  />
                );
              })}
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
