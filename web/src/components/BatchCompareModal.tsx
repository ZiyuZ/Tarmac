import { lazy, Suspense, useEffect, useMemo, useState } from 'react';
import { ExportCsvButton } from './analytics/ExportCsvButton';
import { exportCsv } from './analytics/csv';
import { useChartPrefs } from '../hooks/useChartPrefs';
import { MetricSearch, NoMatchingMetrics } from './MetricSearch';
import { metricMatcher } from './analytics/metrics';
import type { Goal } from './analytics/metrics';
import { comparisonColumns, configColumns, comparisonCsv } from './analytics/comparison';
import { ComparisonTable } from './analytics/ComparisonTable';
import { api } from '../api';
import { interpolate, useI18n } from '../i18n';
import type { BatchMetricsSummary } from '../types';
import {
  Dialog,
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from './ui/dialog';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from './ui/select';
import { Tabs, TabsList, TabsTrigger } from './ui/tabs';
import { Alert } from './ui/alert';
import { LoadingState } from './ui/loading-state';

const ComparisonCurves = lazy(() =>
  import('./analytics/ComparisonCurves').then((m) => ({ default: m.ComparisonCurves })),
);
type ComparisonMode = 'test' | 'latest' | 'curves' | 'config';

interface BatchCompareModalProps {
  batchId: string | null;
  onClose: () => void;
  onSelectJob: (jobId: string) => void;
}

export function BatchCompareModal({ batchId, onClose, onSelectJob }: BatchCompareModalProps) {
  const { t } = useI18n();
  const { prefs } = useChartPrefs();
  const [exportSlot, setExportSlot] = useState<HTMLDivElement | null>(null);
  const [summary, setSummary] = useState<BatchMetricsSummary | null>(null);
  const [error, setError] = useState('');
  const [query, setQuery] = useState('');
  const [selection, setMode] = useState<ComparisonMode | null>(null);
  const [sortCol, setSortCol] = useState<string>('job_name');
  const [sortAsc, setSortAsc] = useState(true);

  useEffect(() => {
    if (!batchId) return;
    let cancelled = false;
    setSummary(null);
    setQuery('');
    setError('');
    api
      .getBatchMetricsSummary(batchId)
      .then((res) => {
        if (cancelled) return;
        setSummary(res);
        setMode(null);
        setSortCol('job_name');
        setSortAsc(true);
      })
      .catch((err) => {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : 'Failed to load batch metrics');
          setSummary(null);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [batchId]);

  const final = useMemo(() => (summary ? comparisonColumns(summary, 'test') : []), [summary]);
  const latest = useMemo(() => (summary ? comparisonColumns(summary, 'latest') : []), [summary]);
  const config = useMemo(() => configColumns(summary?.rows ?? []), [summary]);
  const mode = selection ?? (final.length ? 'test' : latest.length ? 'latest' : 'config');
  const allColumns = mode === 'test' ? final : latest;
  const columns = useMemo(() => {
    const matches = metricMatcher(query);
    return matches ? allColumns.filter(matches) : allColumns;
  }, [allColumns, query]);
  const fields = mode === 'config' ? config : columns;

  const sortedRows = useMemo(() => {
    const rows = [...(summary?.rows ?? [])];
    const column = columns.find((col) => col.id === sortCol);
    rows.sort((a, b) => {
      if (sortCol === 'job_name') {
        return sortAsc
          ? a.job_name.localeCompare(b.job_name)
          : b.job_name.localeCompare(a.job_name);
      }
      if (sortCol === 'status') {
        return sortAsc ? a.status.localeCompare(b.status) : b.status.localeCompare(a.status);
      }
      if (sortCol === 'node') {
        return sortAsc
          ? (a.node ?? '').localeCompare(b.node ?? '')
          : (b.node ?? '').localeCompare(a.node ?? '');
      }
      const av = column?.sample(a)?.value;
      const bv = column?.sample(b)?.value;
      if (av === undefined) return bv === undefined ? 0 : 1;
      if (bv === undefined) return -1;
      return sortAsc ? av - bv : bv - av;
    });
    return rows;
  }, [summary, sortCol, sortAsc, columns]);

  const handleSort = (col: string, goal?: Goal | null) => {
    if (sortCol === col) {
      setSortAsc((prev) => !prev);
    } else {
      setSortCol(col);
      setSortAsc(goal !== 'max');
    }
  };

  const openJob = (id: string) => {
    onSelectJob(id);
    onClose();
  };
  const modes = [
    { value: 'test', label: t.batches.tabTestFinal, enabled: final.length },
    { value: 'latest', label: t.batches.tabLatest, enabled: latest.length },
    { value: 'curves', label: t.analytics.curves, enabled: latest.length },
    { value: 'config', label: t.metrics.details, enabled: config.length },
  ].filter((item) => item.enabled);
  const changeMode = (value: string) => {
    setSortCol('job_name');
    setSortAsc(true);
    setMode(value as ComparisonMode);
  };
  const hasData = !!summary?.rows.length && (mode === 'config' ? config : allColumns).length > 0;

  return (
    <Dialog open={!!batchId} onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        className="h-[min(88dvh,48rem)] max-w-6xl"
        onEscapeKeyDown={(event) => {
          if (query && event.target instanceof HTMLInputElement) {
            event.preventDefault();
            setQuery('');
          }
        }}
      >
        <DialogHeader>
          <DialogTitle>{t.batches.compareTitle}</DialogTitle>
          <DialogDescription>
            {interpolate(t.batches.compareSubtitle, { id: batchId ?? '' })}
          </DialogDescription>
        </DialogHeader>
        <DialogBody className="flex min-w-0 flex-col gap-3">
          {hasData && (
            <div className="flex shrink-0 items-center justify-between gap-2">
              <Tabs className="hidden sm:block" value={mode} onValueChange={changeMode}>
                <TabsList aria-label={t.batches.compareTitle} className="h-7 [&>button]:px-2">
                  {modes.map(({ value, label }) => (
                    <TabsTrigger key={value} value={value}>
                      {label}
                    </TabsTrigger>
                  ))}
                </TabsList>
              </Tabs>
              <Select value={mode} onValueChange={changeMode}>
                <SelectTrigger
                  aria-label={t.batches.compareTitle}
                  className="h-7 min-w-0 max-w-40 px-2 sm:hidden"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {modes.map(({ value, label }) => (
                    <SelectItem key={value} value={value}>
                      {label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <div className="ml-auto flex shrink-0 items-center gap-1.5" ref={setExportSlot}>
                {mode !== 'curves' && fields.length > 0 && (
                  <ExportCsvButton
                    onClick={() =>
                      exportCsv(
                        batchId + '-' + mode,
                        comparisonCsv(sortedRows, fields),
                      )
                    }
                  />
                )}
              </div>
            </div>
          )}
          {hasData && mode !== 'config' && <MetricSearch value={query} onChange={setQuery} />}
          {error ? (
            <Alert tone="danger">{error}</Alert>
          ) : !summary ? (
            <LoadingState label={t.batches.compareLoading} />
          ) : !hasData ? (
            <div className="rounded-lg border border-dashed border-[var(--border-hairline)] py-12 text-center text-xs text-[var(--text-muted)]">
              {t.batches.compareEmpty}
            </div>
          ) : !fields.length ? (
            <NoMatchingMetrics />
          ) : mode === 'curves' ? (
            <Suspense
              fallback={
                <LoadingState variant="chart" label={t.batches.compareLoading} className="h-64" />
              }
            >
              <ComparisonCurves
                exportSlot={exportSlot}
                summary={summary}
                columns={columns}
              />
            </Suspense>
          ) : (
            <ComparisonTable
              key={mode}
              rows={sortedRows}
              fields={fields}
              decimals={prefs.metricDecimals}
              sortCol={sortCol}
              sortAsc={sortAsc}
              onSort={handleSort}
              onSelectJob={openJob}
            />
          )}
        </DialogBody>
      </DialogContent>
    </Dialog>
  );
}
