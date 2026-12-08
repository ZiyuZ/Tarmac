import { useEffect, useMemo, useRef, useState } from 'react';
import * as Plot from '@observablehq/plot';
import { useI18n } from '../i18n';
import type { JobMetric } from '../types';
import { computeEMA } from '../utils';
import type { Theme } from '../hooks/useTheme';
import { Button } from './ui/button';
import { Card } from './ui/card';
import { Switch } from './ui/switch';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from './ui/table';

const ACADEMIC_PALETTE = [
  '#0072B2', // Blue
  '#D55E00', // Vermilion
  '#009E73', // Bluish green
  '#CC79A7', // Reddish purple
  '#E69F00', // Orange
  '#56B4E9', // Sky blue
  '#F0E442', // Yellow
  '#4E79A7', // Slate
];

interface MetricsPlotProps {
  metrics: JobMetric[];
  theme: Theme;
}

interface PlotPoint {
  x: number;
  value: number;
  series: string;
}

export function MetricsPlot({ metrics, theme }: MetricsPlotProps) {
  const { t } = useI18n();
  const containerRef = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);

  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;
    const ro = new ResizeObserver((entries) => {
      const w = Math.floor(entries[0].contentRect.width);
      setWidth((prev) => (Math.abs(prev - w) > 1 ? w : prev));
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  const [emaEnabled, setEmaEnabled] = useState(true);
  const [smoothing, setSmoothing] = useState(0.6);
  const [showTable, setShowTable] = useState(false);
  const [sortKey, setSortKey] = useState<string>('step');
  const [sortAsc, setSortAsc] = useState(false);
  const [selectedMetrics, setSelectedMetrics] = useState<string[] | null>(null);

  const metricKeys = useMemo(() => {
    const keys = new Set<string>();
    for (const m of metrics) {
      if (m.metrics) {
        for (const k of Object.keys(m.metrics)) {
          keys.add(k);
        }
      }
    }
    return Array.from(keys).sort();
  }, [metrics]);

  const activeKeys = useMemo(() => {
    if (selectedMetrics === null) return metricKeys;
    return selectedMetrics.filter((k) => metricKeys.includes(k));
  }, [selectedMetrics, metricKeys]);

  const { rawPoints, smoothedPoints } = useMemo(() => {
    const raw: PlotPoint[] = [];
    const smoothed: PlotPoint[] = [];

    for (const key of activeKeys) {
      const seriesPts: { x: number; y: number }[] = [];
      metrics.forEach((m, idx) => {
        const val = m.metrics?.[key];
        if (typeof val === 'number' && Number.isFinite(val)) {
          const xVal = m.step ?? m.percent ?? idx + 1;
          seriesPts.push({ x: xVal, y: val });
        }
      });

      const emaVals = emaEnabled
        ? computeEMA(
            seriesPts.map((p) => p.y),
            smoothing,
          )
        : seriesPts.map((p) => p.y);

      seriesPts.forEach((pt, i) => {
        raw.push({ x: pt.x, value: pt.y, series: key });
        smoothed.push({ x: pt.x, value: emaVals[i], series: key });
      });
    }

    return { rawPoints: raw, smoothedPoints: smoothed };
  }, [metrics, activeKeys, emaEnabled, smoothing]);

  useEffect(() => {
    const el = containerRef.current;
    if (!el || smoothedPoints.length === 0) return;

    const isDark = theme === 'dark';
    const fg = isDark ? '#d1d5db' : '#374151';
    const gridColor = isDark ? 'rgba(255,255,255,0.08)' : 'rgba(0,0,0,0.07)';

    const marks: Plot.Markish[] = [
      Plot.gridY({ stroke: gridColor, strokeDasharray: '2,3' }),
      Plot.gridX({ stroke: gridColor, strokeDasharray: '2,3' }),
    ];

    if (emaEnabled && smoothing > 0) {
      marks.push(
        Plot.lineY(rawPoints, {
          x: 'x',
          y: 'value',
          stroke: 'series',
          strokeWidth: 1.25,
          strokeOpacity: 0.2,
        }),
      );
    }

    marks.push(
      Plot.lineY(smoothedPoints, {
        x: 'x',
        y: 'value',
        stroke: 'series',
        strokeWidth: 2,
      }),
    );

    if (metrics.length <= 100) {
      marks.push(
        Plot.dot(smoothedPoints, {
          x: 'x',
          y: 'value',
          r: 2.5,
          fill: 'series',
          stroke: 'var(--bg-surface)',
          strokeWidth: 1,
        }),
      );
    }

    marks.push(
      Plot.crosshairX(smoothedPoints, {
        x: 'x',
        y: 'value',
        color: 'series',
      }),
    );

    const chart = Plot.plot({
      width: Math.max(width || el.clientWidth || 680, 420),
      height: 300,
      marginLeft: 56,
      marginRight: 28,
      marginTop: 22,
      marginBottom: 40,
      style: {
        fontFamily: 'var(--font-sans)',
        fontSize: '11px',
        background: 'transparent',
        overflow: 'visible',
        color: fg,
      },
      x: {
        label: t.metrics.step,
        grid: false,
      },
      y: {
        label: t.metrics.value,
        nice: true,
      },
      color: {
        domain: metricKeys,
        range: ACADEMIC_PALETTE,
        legend: true,
      },
      marks,
    });

    el.innerHTML = '';
    el.appendChild(chart);

    return () => {
      chart.remove();
    };
  }, [rawPoints, smoothedPoints, metricKeys, emaEnabled, smoothing, theme, width, t.metrics.step, t.metrics.value]);

  const toggleMetricKey = (key: string) => {
    setSelectedMetrics((prev) => {
      const current = prev ?? metricKeys;
      if (current.includes(key)) {
        const next = current.filter((k) => k !== key);
        return next.length === 0 ? current : next;
      }
      return [...current, key];
    });
  };

  const sortedRows = useMemo(() => {
    const rows = [...metrics];
    rows.sort((a, b) => {
      let av = 0;
      let bv = 0;
      if (sortKey === 'step') {
        av = a.step ?? a.id;
        bv = b.step ?? b.id;
      } else if (sortKey === 'percent') {
        av = a.percent ?? 0;
        bv = b.percent ?? 0;
      } else {
        av = a.metrics?.[sortKey] ?? Number.NEGATIVE_INFINITY;
        bv = b.metrics?.[sortKey] ?? Number.NEGATIVE_INFINITY;
      }
      return sortAsc ? av - bv : bv - av;
    });
    return rows;
  }, [metrics, sortKey, sortAsc]);

  const handleSort = (key: string) => {
    if (sortKey === key) {
      setSortAsc(!sortAsc);
    } else {
      setSortKey(key);
      setSortAsc(false);
    }
  };

  if (metrics.length === 0) {
    return (
      <Card className="border-dashed px-6 py-10 text-center">
        <p className="text-xs font-medium text-[var(--text-secondary)]">
          {t.metrics.emptyTitle}
        </p>
        <p className="mt-1 font-mono text-[11px] text-[var(--text-muted)]">
          {t.metrics.emptyHint}
        </p>
      </Card>
    );
  }

  return (
    <div className="space-y-3">
      {/* Controls Bar */}
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-subtle)]/50 px-3 py-2">
        <div className="flex flex-wrap items-center gap-1.5">
          {metricKeys.map((k, idx) => {
            const active = activeKeys.includes(k);
            const color = ACADEMIC_PALETTE[idx % ACADEMIC_PALETTE.length];
            return (
              <button
                key={k}
                type="button"
                onClick={() => toggleMetricKey(k)}
                className={`inline-flex items-center gap-1.5 rounded-md border px-2 py-0.5 font-mono text-[11px] transition-colors cursor-pointer ${
                  active
                    ? 'border-[var(--border-strong)] bg-[var(--bg-surface)] text-[var(--text-primary)]'
                    : 'border-transparent bg-transparent text-[var(--text-muted)] opacity-60 hover:opacity-100'
                }`}
              >
                <span className="h-2 w-2 rounded-full" style={{ backgroundColor: color }} />
                {k}
              </button>
            );
          })}
        </div>

        <div className="flex flex-wrap items-center gap-3">
          <label className="inline-flex items-center gap-2 text-xs text-[var(--text-secondary)] cursor-pointer">
            <Switch checked={emaEnabled} onCheckedChange={setEmaEnabled} />
            <span>{t.metrics.emaSmoothing}</span>
          </label>
          {emaEnabled && (
            <div className="flex items-center gap-2">
              <input
                type="range"
                min={0}
                max={0.95}
                step={0.05}
                value={smoothing}
                onChange={(e) => setSmoothing(Number(e.target.value))}
                className="w-20 accent-[var(--accent)]"
              />
              <span className="w-8 tabular-nums font-mono text-[11px] text-[var(--text-muted)]">
                {smoothing.toFixed(2)}
              </span>
            </div>
          )}
          <Button size="sm" variant="outline" onClick={() => setShowTable((v) => !v)}>
            {showTable ? t.metrics.hideTable : t.metrics.rawTable}
          </Button>
        </div>
      </div>

      {/* Observable Plot SVG Container */}
      <Card className="p-4">
        <div ref={containerRef} className="tarmac-plot w-full overflow-x-auto" />
      </Card>

      {/* Sortable Raw Metrics Table */}
      {showTable && (
        <Card className="max-h-72 overflow-auto">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead
                  onClick={() => handleSort('step')}
                  className="cursor-pointer hover:text-[var(--text-primary)]"
                >
                  {t.metrics.step} {sortKey === 'step' ? (sortAsc ? '↑' : '↓') : ''}
                </TableHead>
                <TableHead
                  onClick={() => handleSort('percent')}
                  className="cursor-pointer hover:text-[var(--text-primary)]"
                >
                  {t.metrics.progress} {sortKey === 'percent' ? (sortAsc ? '↑' : '↓') : ''}
                </TableHead>
                {metricKeys.map((k) => (
                  <TableHead
                    key={k}
                    onClick={() => handleSort(k)}
                    className="cursor-pointer font-mono hover:text-[var(--text-primary)]"
                  >
                    {k} {sortKey === k ? (sortAsc ? '↑' : '↓') : ''}
                  </TableHead>
                ))}
              </TableRow>
            </TableHeader>
            <TableBody className="font-mono text-[11px]">
              {sortedRows.map((row) => (
                <TableRow key={row.id}>
                  <TableCell className="text-[var(--text-primary)]">
                    {row.step ?? '—'}
                  </TableCell>
                  <TableCell className="text-[var(--text-muted)]">
                    {row.percent !== undefined ? `${row.percent.toFixed(1)}%` : '—'}
                  </TableCell>
                  {metricKeys.map((k) => {
                    const val = row.metrics?.[k];
                    return (
                      <TableCell key={k} className="text-[var(--text-secondary)]">
                        {val !== undefined ? val.toPrecision(5) : '—'}
                      </TableCell>
                    );
                  })}
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </Card>
      )}
    </div>
  );
}
