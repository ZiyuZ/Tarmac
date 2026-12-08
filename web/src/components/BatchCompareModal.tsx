import { useEffect, useMemo, useState } from 'react';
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
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from './ui/table';
import { Tabs, TabsList, TabsTrigger } from './ui/tabs';

interface BatchCompareModalProps {
  batchId: string | null;
  onClose: () => void;
  onSelectJob: (jobId: string) => void;
}

const MINIMIZE_PATTERNS = ['loss', 'err', 'mse', 'mae', 'perplexity'];

function isMinimizeMetric(key: string): boolean {
  const lower = key.toLowerCase();
  return MINIMIZE_PATTERNS.some((p) => lower.includes(p));
}

export function BatchCompareModal({
  batchId,
  onClose,
  onSelectJob,
}: BatchCompareModalProps) {
  const { t } = useI18n();
  const [summary, setSummary] = useState<BatchMetricsSummary | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [mode, setMode] = useState<'test' | 'latest'>('test');
  const [sortCol, setSortCol] = useState<string>('job_name');
  const [sortAsc, setSortAsc] = useState(true);

  useEffect(() => {
    if (!batchId) return;
    let cancelled = false;
    setLoading(true);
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
    return mode === 'test' ? summary.test_columns ?? [] : summary.latest_columns ?? [];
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
        return sortAsc
          ? a.status.localeCompare(b.status)
          : b.status.localeCompare(a.status);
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

  return (
    <Dialog open={!!batchId} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-w-4xl">
        <DialogHeader>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <DialogTitle>{t.batches.compareTitle}</DialogTitle>
              <DialogDescription>
                {interpolate(t.batches.compareSubtitle, { id: batchId ?? '' })}
              </DialogDescription>
            </div>
            <Tabs value={mode} onValueChange={(v) => setMode(v as 'test' | 'latest')}>
              <TabsList>
                <TabsTrigger value="test">{t.batches.tabTestFinal}</TabsTrigger>
                <TabsTrigger value="latest">{t.batches.tabLatest}</TabsTrigger>
              </TabsList>
            </Tabs>
          </div>
        </DialogHeader>
        <DialogBody>
          {error && (
            <div className="mb-3 rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-600 dark:text-rose-300">
              {error}
            </div>
          )}

          {loading ? (
            <div className="py-12 text-center text-xs text-[var(--text-muted)]">
              {t.batches.compareLoading}
            </div>
          ) : !summary || summary.rows.length === 0 || columns.length === 0 ? (
            <div className="rounded-lg border border-dashed border-[var(--border-hairline)] py-12 text-center text-xs text-[var(--text-muted)]">
              {t.batches.compareEmpty}
            </div>
          ) : (
            <div className="max-h-[60vh] overflow-auto rounded-lg border border-[var(--border-hairline)]">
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
                                  ? 'font-bold text-emerald-700 dark:text-emerald-300'
                                  : 'text-[var(--text-secondary)]'
                              }`}
                            >
                              {typeof val === 'number' ? val.toPrecision(5) : '—'}
                            </TableCell>
                          );
                        })}
                      </TableRow>
                    );
                  })}
                </TableBody>
              </Table>
            </div>
          )}
        </DialogBody>
      </DialogContent>
    </Dialog>
  );
}
