import { useMemo, useState } from 'react';
import { useLogWindow } from '../../hooks/useLogWindow';
import { ChevronDown, ChevronUp, Search, Terminal } from 'lucide-react';
import { useI18n } from '../../i18n';
import {
  type LogSnapshot,
  type LogFilter,
  filterLogs,
  indexMatches,
  lineForMatch,
} from '../../logViewer';
import type { Job, JobAttempt } from '../../types';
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
  previous?: JobAttempt;
  loading: boolean;
  logs: LogSnapshot;
  logError: string;
  filter: LogFilter;
  onFilter: (filter: LogFilter) => void;
}

export function LogsPanel({
  job,
  previous,
  loading,
  logs,
  logError,
  filter,
  onFilter,
}: LogsPanelProps) {
  const { t } = useI18n();
  const [autoScroll, setAutoScroll] = useState(true);
  const [query, setQuery] = useState('');
  const [selected, setSelected] = useState(0);
  const [raw, setRaw] = useState(false);
  const { lines: logLines, options } = logs;
  const records = useMemo(() => filterLogs(logLines, filter, raw), [logLines, filter, raw]);
  const matches = useMemo(() => indexMatches(records, query, raw), [records, raw, query]);
  const total = matches?.total ?? 0;
  const current = Math.min(selected, total - 1);
  const activeLine = matches && total ? lineForMatch(matches.counts, current) : -1;

  const navigate = (direction: number) => {
    if (!total) return;
    setAutoScroll(false);
    setSelected((current + direction + total) % total);
  };

  const { container, slice, onScroll, view } = useLogWindow(
    records.length,
    JSON.stringify([filter, raw]),
    autoScroll,
    () => setAutoScroll(false),
    activeLine,
    JSON.stringify([query, current]),
    loading,
  );
  const { first, last, top, height: pageHeight } = view;

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-2">
      {previous && (
        <div className="flex flex-wrap items-baseline gap-x-3 text-xs empty:hidden text-[var(--text-secondary)] [overflow-wrap:anywhere]">
          {previous.status && <span>{t.status[previous.status]}</span>}
          {previous.assigned_node && <span>{previous.assigned_node}</span>}
          {previous.exit_code !== undefined && (
            <span>
              {t.jobDetail.exitCode} {previous.exit_code}
            </span>
          )}
          {previous.failure_reason && previous.failure_reason !== `exit ${previous.exit_code}` && (
            <span>{previous.failure_kind === 'write_restriction_suspected'
              ? t.batches.writeRestrictedReason : previous.failure_reason}</span>
          )}
        </div>
      )}
      {logError && (
        <Alert tone="danger" className="shrink-0">
          {logError}
        </Alert>
      )}
      <div className="flex shrink-0 flex-wrap items-center gap-2">
        <LogFilters
          filter={filter}
          options={options}
          onChange={(next) => {
            setSelected(0);
            onFilter(next);
          }}
        />
        <div className="flex h-8 min-w-32 flex-1 items-center @max-[560px]:order-1 @max-[560px]:not-first:basis-[calc(100%-6rem)]">
          <div className="relative flex min-w-0 flex-1 items-center">
            <Search className="pointer-events-none absolute left-2 h-3.5 w-3.5 text-[var(--text-muted)]" />
            <Input
              type="search"
              aria-label={t.logViewer.search}
              placeholder={t.logViewer.search}
              value={query}
              className="min-w-0 pl-7"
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
                size="icon"
                aria-label={t.logViewer.previous}
                disabled={!total}
                onClick={() => navigate(-1)}
              >
                <ChevronUp className="h-4 w-4" />
              </Button>
              <Button
                variant="ghost"
                size="icon"
                aria-label={t.logViewer.next}
                disabled={!total}
                onClick={() => navigate(1)}
              >
                <ChevronDown className="h-4 w-4" />
              </Button>
            </div>
          )}
        </div>
        {logLines.length > 0 && (
          <Button
            size="sm"
            className="h-8 rounded-lg px-2 text-xs"
            variant={raw ? 'secondary' : 'outline'}
            aria-pressed={raw}
            onClick={() => {
              setRaw(!raw);
              setSelected(0);
            }}
          >
            {t.logViewer.raw}
          </Button>
        )}
        <label className="flex h-8 @max-[560px]:order-2 cursor-pointer items-center gap-1.5 text-xs text-[var(--text-secondary)]">
          <span className={query ? '@max-[374px]:sr-only' : undefined}>{t.logViewer.follow}</span>
          <Switch checked={autoScroll} onCheckedChange={setAutoScroll} />
        </label>
      </div>
      <div
        ref={container}
        tabIndex={0}
        aria-label={t.jobDetail.tabLogs}
        onScroll={onScroll}
        className="@container/logs min-h-0 flex-1 overflow-x-hidden overflow-y-auto rounded-lg border border-[var(--border-hairline)] bg-[var(--log-bg)] font-mono text-[11.5px] text-[var(--text-primary)] [overflow-anchor:none] [scrollbar-gutter:stable]"
      >
        {loading ? (
          <LoadingState variant="logs" />
        ) : !records.length ? (
          !logError && (
            <div className="flex h-full min-h-20 flex-col items-center justify-center gap-2 text-center font-sans text-xs text-[var(--text-muted)]">
              <Terminal className="size-5" aria-hidden="true" />
              {logLines.length && (filter.level !== 'all' || filter.source !== 'all')
                ? t.jobDetail.noMatchingLogs
                : previous && !previous.log_available
                  ? t.logViewer.missing
                  : previous || isTerminalStatus(job.status)
                    ? t.jobDetail.emptyLogs
                    : job.execution_id
                      ? t.jobDetail.waitingLogs
                      : t.jobDetail.notStartedLogs}
            </div>
          )
        ) : (
          <div className="relative overflow-y-clip" style={{ height: pageHeight }}>
            <div ref={slice} className="absolute inset-x-0" style={{ top }}>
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
