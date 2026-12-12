import { lazy, Suspense, useEffect, useMemo, useState } from 'react';
import { Download } from 'lucide-react';
import { Button } from './ui/button';
import { exportCsv } from './analytics/csv';
import { useChartPrefs } from '../hooks/useChartPrefs';
import { isMinimizeMetric } from './analytics/metrics';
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
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from './ui/table';
import { Tabs, TabsList, TabsTrigger } from './ui/tabs';
import { Alert } from './ui/alert';

const ComparisonCurves = lazy(() =>
  import('./analytics/ComparisonCurves').then((m) => ({ default: m.ComparisonCurves })),
);
type ComparisonMode = 'test' | 'latest' | 'curves';

interface BatchCompareModalProps {
  batchId: string | null;
  onClose: () => void;
  onSelectJob: (jobId: string) => void;
}

export function BatchCompareModal({ batchId, onClose, onSelectJob }: BatchCompareModalProps) {
  const { t } = useI18n();
  const { prefs } = useChartPrefs();
  const [summary, setSummary] = useState<BatchMetricsSummary | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [mode, setMode] = useState<ComparisonMode>('test');
  const [sortCol, setSortCol] = useState<string>('job_name');
  const [sortAsc, setSortAsc] = useState(true);

  useEffect(() => {
    if (!batchId) return;
    let cancelled = false;
    setLoading(true);
    setSummary(null);
    setError('');
    api
      .getBatchMetricsSummary(batchId)
      .then((res) => {
        if (cancelled) return;
        setSummary(res);
        setMode(res.test_columns && res.test_columns.length > 0 ? 'test' : 'latest');
        setSortCol('job_name');
        setSortAsc(true);
      })
      .catch((err) => {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : 'Failed to load batch metrics');
          setSummary(null);
        }
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [batchId]);

  const columns = useMemo(() => {
    if (!summary) return [];
    return mode === 'test' ? (summary.test_columns ?? []) : (summary.latest_columns ?? []);
  }, [summary, mode]);

  const bestByColumn = useMemo(() => {
    const best: Record<string, number> = {};
    if (!summary) return best;
    for (const col of columns) {
      const minimize = isMinimizeMetric(col);
      let bestVal: number | undefined;
      for (const row of summary.rows ?? []) {
        const map = mode === 'test' ? row.test_metrics : row.latest_metrics;
        const val = map?.[col];
        if (typeof val !== 'number' || !Number.isFinite(val)) continue;
        if (bestVal === undefined) {
          bestVal = val;
        } else if (minimize ? val < bestVal : val > bestVal) {
          bestVal = val;
        }
      }
      if (bestVal !== undefined) best[col] = bestVal;
    }
    return best;
  }, [summary, columns, mode]);

  const sortedRows = useMemo(() => {
    const rows = [...(summary?.rows ?? [])];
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
      const aMap = mode === 'test' ? a.test_metrics : a.latest_metrics;
      const bMap = mode === 'test' ? b.test_metrics : b.latest_metrics;
      const av = aMap?.[sortCol] ?? Number.NEGATIVE_INFINITY;
      const bv = bMap?.[sortCol] ?? Number.NEGATIVE_INFINITY;
      return sortAsc ? av - bv : bv - av;
    });
    return rows;
  }, [summary, sortCol, sortAsc, mode]);

  const handleSort = (col: string) => {
    if (sortCol === col) {
      setSortAsc((prev) => !prev);
    } else {
      setSortCol(col);
      setSortAsc(col === 'job_name' || col === 'status' || col === 'node' || isMinimizeMetric(col));
    }
  };

  const download = () => {
    exportCsv(batchId + '-' + mode, [
      ['job_id', 'job_name', 'status', 'node', ...columns],
      ...sortedRows.map((row) => [
        row.job_id,
        row.job_name,
        row.status,
        row.node,
        ...columns.map((key) => (mode === 'test' ? row.test_metrics : row.latest_metrics)?.[key]),
      ]),
    ]);
  };

  return (
    <Dialog open={!!batchId} onOpenChange={(o) => !o && onClose()}>
      {/* Reserve space before the summary and the chart bundle arrive. */}
      <DialogContent className="h-[min(85dvh,34rem)] max-w-4xl">
        <DialogHeader>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="min-w-0 [overflow-wrap:anywhere]">
              <DialogTitle>{t.batches.compareTitle}</DialogTitle>
              <DialogDescription>
                {interpolate(t.batches.compareSubtitle, { id: batchId ?? '' })}
              </DialogDescription>
            </div>
            <Tabs
              value={mode}
              onValueChange={(v) => {
                setSortCol('job_name');
                setSortAsc(true);
                setMode(v as ComparisonMode);
              }}
            >
              <TabsList className="h-auto flex-wrap [&>button]:px-2 [&>button]:py-1">
                <TabsTrigger value="test">{t.batches.tabTestFinal}</TabsTrigger>
                <TabsTrigger value="latest">{t.batches.tabLatest}</TabsTrigger>
                <TabsTrigger value="curves" disabled={!summary?.latest_columns?.length}>
                  {t.analytics.curves}
                </TabsTrigger>
              </TabsList>
            </Tabs>
          </div>
        </DialogHeader>
        <DialogBody className="flex flex-col">
          {error && (
            <Alert tone="danger" className="mb-3">
              {error}
            </Alert>
          )}

          {loading ? (
            <div className="py-12 text-center text-xs text-[var(--text-muted)]">
              {t.batches.compareLoading}
            </div>
          ) : !summary || summary.rows.length === 0 || columns.length === 0 ? (
            <div className="rounded-lg border border-dashed border-[var(--border-hairline)] py-12 text-center text-xs text-[var(--text-muted)]">
              {t.batches.compareEmpty}
            </div>
          ) : mode === 'curves' ? (
            <Suspense
              fallback={
                <span role="status" className="text-xs">
                  {t.batches.compareLoading}
                </span>
              }
            >
              <ComparisonCurves
                prefs={prefs}
                summary={summary}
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
                  <TableHeader>
                    <TableRow>
                      <TableHead
                        onClick={() => handleSort('job_name')}
                        className="cursor-pointer whitespace-nowrap hover:text-[var(--text-primary)]"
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
                      {columns.map((col) => (
                        <TableHead
                          key={col}
                          onClick={() => handleSort(col)}
                          className="cursor-pointer whitespace-nowrap text-right font-mono hover:text-[var(--text-primary)]"
                        >
                          {col} {sortCol === col ? (sortAsc ? '↑' : '↓') : ''}
                        </TableHead>
                      ))}
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {sortedRows.map((row) => {
                      const metricMap = mode === 'test' ? row.test_metrics : row.latest_metrics;
                      return (
                        <TableRow key={row.job_id}>
                          <TableCell className="whitespace-nowrap">
                            <button
                              type="button"
                              onClick={() => {
                                onSelectJob(row.job_id);
                                onClose();
                              }}
                              className="font-medium text-[var(--text-primary)] hover:underline cursor-pointer"
                            >
                              {row.job_name}
                            </button>
                          </TableCell>
                          <TableCell className="whitespace-nowrap">
                            <JobStatusBadge status={row.status} />
                          </TableCell>
                          <TableCell className="whitespace-nowrap font-mono text-[11px] text-[var(--text-muted)]">
                            {row.node || '—'}
                          </TableCell>
                          {columns.map((col) => {
                            const val = metricMap?.[col];
                            const isBest =
                              typeof val === 'number' &&
                              bestByColumn[col] !== undefined &&
                              val === bestByColumn[col];
                            return (
                              <TableCell
                                key={col}
                                className={`whitespace-nowrap text-right font-mono text-[11px] tabular-nums ${
                                  isBest
                                    ? 'font-bold text-[var(--success-text)]'
                                    : 'text-[var(--text-secondary)]'
                                }`}
                              >
                                {typeof val === 'number' ? formatMetric(val, prefs.metricDecimals) : '—'}
                              </TableCell>
                            );
                          })}
                        </TableRow>
                      );
                    })}
                  </TableBody>
                </Table>
              </div>
            </>
          )}
        </DialogBody>
      </DialogContent>
    </Dialog>
  );
}
