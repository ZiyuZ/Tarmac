import { Hint } from './ui/tooltip';
import { lazy, Suspense, useEffect, useMemo, useState } from 'react';
import { Download } from 'lucide-react';
import { Button } from './ui/button';
import { exportCsv } from './analytics/csv';
import { useChartPrefs } from '../hooks/useChartPrefs';
import type { Goal } from './analytics/metrics';
import { comparisonColumns, configColumns, sampleTitle } from './analytics/comparison';
import { formatMetric } from '../utils';
import { api } from '../api';
import { interpolate, useI18n } from '../i18n';
import type { BatchMetricsSummary } from '../types';
import { JobStatusBadge } from './StatusBadge';
import {
  Dialog,
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from './ui/dialog';
import { Table, MetricTableBody, TableCell, TableHead, TableHeader, TableRow } from './ui/table';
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
  const [summary, setSummary] = useState<BatchMetricsSummary | null>(null);
  const [error, setError] = useState('');
  const [selection, setMode] = useState<ComparisonMode | null>(null);
  const [sortCol, setSortCol] = useState<string>('job_name');
  const [sortAsc, setSortAsc] = useState(true);

  useEffect(() => {
    if (!batchId) return;
    let cancelled = false;
    setSummary(null);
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
  const columns = mode === 'test' ? final : latest;
  const showConfig = mode === 'config';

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

  const download = () => {
    exportCsv(batchId + '-' + mode, [
      [
        'job_id',
        'job_name',
        'status',
        'node',
        ...(showConfig ? config.map((col) => col.name) : columns.map((col) => col.name)),
      ],
      ...sortedRows.map((row) => [
        row.job_id,
        row.job_name,
        row.status,
        row.node,
        ...(showConfig
          ? config.map((col) => col.value(row))
          : columns.map((col) => col.sample(row)?.value)),
      ]),
    ]);
  };

  return (
    <Dialog open={!!batchId} onOpenChange={(o) => !o && onClose()}>
      {/* Reserve space before the summary and the chart bundle arrive. */}
      <DialogContent className="h-[min(85dvh,39rem)] max-w-4xl">
        <DialogHeader>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="min-w-0 [overflow-wrap:anywhere]">
              <DialogTitle>{t.batches.compareTitle}</DialogTitle>
              <DialogDescription>
                {interpolate(t.batches.compareSubtitle, { id: batchId ?? '' })}
              </DialogDescription>
            </div>
            {(final.length > 0 || latest.length > 0) && (
              <Tabs
                value={mode}
                onValueChange={(v) => {
                  setSortCol('job_name');
                  setSortAsc(true);
                  setMode(v as ComparisonMode);
                }}
              >
                <TabsList className="h-auto flex-wrap [&>button]:px-2 [&>button]:py-1">
                  <TabsTrigger value="test" disabled={!final.length}>
                    {t.batches.tabTestFinal}
                  </TabsTrigger>
                  <TabsTrigger value="latest" disabled={!latest.length}>
                    {t.batches.tabLatest}
                  </TabsTrigger>
                  <TabsTrigger value="curves" disabled={!latest.length}>
                    {t.analytics.curves}
                  </TabsTrigger>
                  {config.length > 0 && (
                    <TabsTrigger value="config">{t.metrics.details}</TabsTrigger>
                  )}
                </TabsList>
              </Tabs>
            )}
          </div>
        </DialogHeader>
        <DialogBody className="flex flex-col">
          {error ? (
            <Alert tone="danger" className="mb-3">
              {error}
            </Alert>
          ) : !summary ? (
            <LoadingState label={t.batches.compareLoading} />
          ) : summary.rows.length === 0 || (showConfig ? !config.length : !columns.length) ? (
            <div className="rounded-lg border border-dashed border-[var(--border-hairline)] py-12 text-center text-xs text-[var(--text-muted)]">
              {t.batches.compareEmpty}
            </div>
          ) : mode === 'curves' ? (
            <Suspense
              fallback={
                <LoadingState variant="chart" label={t.batches.compareLoading} className="h-64" />
              }
            >
              <ComparisonCurves
                prefs={prefs}
                summary={summary}
                columns={columns}
                onSelectJob={(id) => {
                  onSelectJob(id);
                  onClose();
                }}
              />
            </Suspense>
          ) : (
            <>
              <div className="mb-2 flex justify-end">
                <Button variant="outline" size="sm" onClick={download}>
                  <Download className="h-3.5 w-3.5" />
                  {t.analytics.csv}
                </Button>
              </div>
              <div className="min-h-0 overflow-auto rounded-lg border border-[var(--border-hairline)]">
                <Table>
                  <TableHeader className="z-20">
                    <TableRow>
                      <TableHead
                        onClick={() => handleSort('job_name')}
                        className="sticky left-0 z-10 cursor-pointer whitespace-nowrap bg-[var(--bg-subtle)] hover:text-[var(--text-primary)]"
                      >
                        {t.batches.colJob} {sortCol === 'job_name' ? (sortAsc ? '↑' : '↓') : ''}
                      </TableHead>
                      <TableHead
                        onClick={() => handleSort('status')}
                        className="cursor-pointer whitespace-nowrap hover:text-[var(--text-primary)]"
                      >
                        {t.batches.colStatus} {sortCol === 'status' ? (sortAsc ? '↑' : '↓') : ''}
                      </TableHead>
                      <TableHead
                        onClick={() => handleSort('node')}
                        className="cursor-pointer whitespace-nowrap hover:text-[var(--text-primary)]"
                      >
                        {t.batches.colNode} {sortCol === 'node' ? (sortAsc ? '↑' : '↓') : ''}
                      </TableHead>
                      {showConfig
                        ? config.map((col) => (
                            <TableHead key={col.name} className="max-w-64 [overflow-wrap:anywhere]">
                              {col.label ? t.metrics[col.label] : col.name}
                            </TableHead>
                          ))
                        : columns.map((col) => (
                            <TableHead
                              key={col.id}
                              className="whitespace-nowrap p-0 text-right hover:text-[var(--text-primary)]"
                            >
                              <Hint
                                text={
                                  col.goal
                                    ? col.goal === 'min'
                                      ? t.metrics.lower
                                      : t.metrics.higher
                                    : undefined
                                }
                              >
                                <button
                                  type="button"
                                  onClick={() => handleSort(col.id, col.goal)}
                                  className="w-full cursor-pointer px-3 py-2 text-right"
                                >
                                  {col.name} {sortCol === col.id ? (sortAsc ? '↑' : '↓') : ''}
                                </button>
                              </Hint>
                            </TableHead>
                          ))}
                    </TableRow>
                  </TableHeader>
                  <MetricTableBody>
                    {sortedRows.map((row) => (
                      <TableRow key={row.job_id}>
                        <TableCell className="sticky left-0 z-10 bg-[var(--bg-surface)]">
                          <Button
                            variant="ghost"
                            size="xs"
                            type="button"
                            onClick={() => {
                              onSelectJob(row.job_id);
                              onClose();
                            }}
                            className="block truncate max-w-[min(15rem,30vw)]"
                          >
                            {row.job_name}
                          </Button>
                        </TableCell>
                        <TableCell className="whitespace-nowrap">
                          <JobStatusBadge status={row.status} />
                        </TableCell>
                        <TableCell className="whitespace-nowrap font-mono text-[11px] text-[var(--text-muted)]">
                          {row.node || '—'}
                        </TableCell>
                        {showConfig
                          ? config.map((col) => (
                              <TableCell key={col.name}>
                                <div className="max-h-36 min-w-20 max-w-72 overflow-auto whitespace-pre-wrap [overflow-wrap:anywhere]">
                                  {col.value(row) ?? '—'}
                                </div>
                              </TableCell>
                            ))
                          : columns.map((col) => {
                              const sample = col.sample(row);
                              const val = sample?.value;
                              const display =
                                val === undefined ? '—' : formatMetric(val, prefs.metricDecimals);
                              const detail =
                                sample &&
                                (sample.epoch !== undefined ||
                                  sample.step !== undefined ||
                                  Number(display) !== val)
                                  ? sampleTitle(sample)
                                  : undefined;
                              const isBest =
                                row.status === 'succeeded' && val !== undefined && val === col.best;
                              return (
                                <TableCell
                                  key={col.id}
                                  aria-label={detail}
                                  className={`whitespace-nowrap text-right tabular-nums ${
                                    isBest
                                      ? 'font-bold text-[var(--success-text)]'
                                      : 'text-[var(--text-secondary)]'
                                  }`}
                                >
                                  {display}
                                </TableCell>
                              );
                            })}
                      </TableRow>
                    ))}
                  </MetricTableBody>
                </Table>
              </div>
            </>
          )}
        </DialogBody>
      </DialogContent>
    </Dialog>
  );
}
