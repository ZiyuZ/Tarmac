import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import * as Plot from '@observablehq/plot';
import { controllerNow } from '../clock';
import { LoadingState } from './ui/loading-state';
import { aggregateUsage } from './analytics/cluster';
import { api } from '../api';
import { useI18n } from '../i18n';
import type { NodeUsagePoint } from '../types';
import { useChartPrefs } from '../hooks/useChartPrefs';
import type { Theme } from '../hooks/useTheme';
import { computeEMA } from '../utils';
import { Tabs, TabsList, TabsTrigger } from './ui/tabs';

const SERIES_PALETTE = [
  '#0072B2', // CPU %
  '#009E73', // RAM %
  '#D55E00', // GPU Util %
  '#CC79A7', // VRAM %
];

type NodeUsagePlotProps = { theme: Theme } & (
  { nodeId: string; clusterIds?: never } | { nodeId?: never; clusterIds: string[] }
);

interface UsagePlotPoint {
  time: Date;
  value: number;
  series: string;
}

export function NodeUsagePlot({ nodeId, clusterIds, theme }: NodeUsagePlotProps) {
  const { t } = useI18n();
  const { prefs } = useChartPrefs();
  const { emaEnabled, emaAlpha } = prefs;
  const [hours, setHours] = useState<'1' | '6' | '24'>('1');
  const [{ points, sampledAt, range }, setHistory] = useState<{
    points: NodeUsagePoint[];
    sampledAt?: number;
    range: number;
  }>({ points: [], range: 1 });
  const [loading, setLoading] = useState(true);
  const [failures, setFailures] = useState(0);
  const idsKey = JSON.stringify(clusterIds?.slice().sort() ?? [nodeId]);
  const isCluster = !!clusterIds;
  const containerRef = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);

  useLayoutEffect(() => {
    const el = containerRef.current;
    if (!el) return;
    setWidth(el.clientWidth);
    const ro = new ResizeObserver((entries) => {
      const w = Math.floor(entries[0].contentRect.width);
      setWidth((prev) => (Math.abs(prev - w) > 1 ? w : prev));
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, [loading, points.length > 0]);

  useEffect(() => {
    let cancelled = false;
    let timer: number;
    const ids: string[] = JSON.parse(idsKey);
    const load = async () => {
      const data: NodeUsagePoint[] = [];
      let failed = 0;
      // Bound simultaneous requests when a cluster has many nodes.
      for (let i = 0; i < ids.length; i += 4) {
        const results = await Promise.allSettled(
          ids.slice(i, i + 4).map((id) => api.getNodeUsage(id, Number(hours))),
        );
        if (cancelled) return;
        for (const result of results) {
          if (result.status === 'fulfilled') {
            for (const point of result.value ?? []) data.push(point);
          } else failed++;
        }
      }
      setFailures(failed);
      if (failed < ids.length || !ids.length)
        setHistory({
          range: Number(hours),
          points: isCluster ? aggregateUsage(data, Number(hours)) : data,
          sampledAt: controllerNow(),
        });
      setLoading(false);
      timer = window.setTimeout(load, 60000);
    };
    setLoading(true);
    setFailures(0);
    load();
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [idsKey, isCluster, hours]);

  const seriesNames = useMemo(
    () => [`${t.nodes.cpu} %`, `${t.nodes.ram} %`, `${t.nodes.gpuUtil} %`, `${t.nodes.vram} %`],
    [t.nodes.cpu, t.nodes.ram, t.nodes.gpuUtil, t.nodes.vram],
  );

  const plotData = useMemo(() => {
    const out: UsagePlotPoint[] = [];
    for (const p of points) {
      const time = new Date(p.created_at * 1000);
      const ramPct = p.mem_total_mb > 0 ? Math.min(100, (p.mem_used_mb / p.mem_total_mb) * 100) : 0;
      const vramPct =
        p.vram_total_mb > 0 ? Math.min(100, (p.vram_used_mb / p.vram_total_mb) * 100) : 0;

      out.push({ time, value: p.cpu_percent, series: seriesNames[0] });
      out.push({ time, value: ramPct, series: seriesNames[1] });
      if (p.vram_total_mb > 0 || p.gpu_util_avg > 0) {
        out.push({ time, value: p.gpu_util_avg, series: seriesNames[2] });
        out.push({ time, value: vramPct, series: seriesNames[3] });
      }
    }
    return out;
  }, [points, seriesNames]);

  const smoothedData = useMemo(() => {
    if (!emaEnabled) return plotData;
    const bySeries = new Map<string, UsagePlotPoint[]>();
    for (const pt of plotData) {
      const list = bySeries.get(pt.series) ?? [];
      list.push(pt);
      bySeries.set(pt.series, list);
    }
    const out: UsagePlotPoint[] = [];
    for (const [, list] of bySeries) {
      const vals = computeEMA(
        list.map((p) => p.value),
        emaAlpha,
      );
      for (let i = 0; i < list.length; i++) {
        out.push({ ...list[i], value: vals[i] });
      }
    }
    return out;
  }, [plotData, emaEnabled, emaAlpha]);

  useLayoutEffect(() => {
    const el = containerRef.current;
    if (!el || plotData.length === 0 || sampledAt === undefined) return;

    const isDark = theme === 'dark';
    const fg = isDark ? '#d1d5db' : '#374151';
    const gridColor = isDark ? 'rgba(255,255,255,0.08)' : 'rgba(0,0,0,0.07)';
    const domainStart = new Date((sampledAt - range * 3600) * 1000);
    const domainEnd = new Date(sampledAt * 1000);

    const activeData = emaEnabled ? smoothedData : plotData;
    const marks: Plot.Markish[] = [
      Plot.gridY({ stroke: gridColor, strokeDasharray: '2,3' }),
      Plot.gridX({ stroke: gridColor, strokeDasharray: '2,3' }),
    ];

    if (emaEnabled) {
      marks.push(
        Plot.lineY(plotData, {
          x: 'time',
          y: 'value',
          z: 'series',
          stroke: 'series',
          strokeWidth: 1,
          strokeOpacity: 0.22,
        }),
      );
    }

    marks.push(
      Plot.lineY(activeData, {
        x: 'time',
        y: 'value',
        z: 'series',
        stroke: 'series',
        strokeWidth: 1.75,
      }),
    );

    if (points.length <= 100) {
      marks.push(
        Plot.dot(activeData, {
          x: 'time',
          y: 'value',
          r: 2.5,
          fill: 'series',
          stroke: 'var(--bg-surface)',
          strokeWidth: 1,
        }),
      );
    }

    // Build one summary entry per timestamp so the floating tooltip shows all series cleanly.
    const byTime = new Map<number, { time: Date; maxVal: number; lines: string[] }>();
    for (const pt of activeData) {
      const ts = pt.time.getTime();
      let bucket = byTime.get(ts);
      if (!bucket) {
        bucket = { time: pt.time, maxVal: pt.value, lines: [] };
        byTime.set(ts, bucket);
      }
      if (pt.value > bucket.maxVal) bucket.maxVal = pt.value;
      bucket.lines.push(`${pt.series}: ${pt.value.toFixed(1)}%`);
    }
    const tipData = Array.from(byTime.values()).map((b) => ({
      time: b.time,
      y: b.maxVal,
      label: `${b.time.toLocaleTimeString([], { hour12: false })}\n${b.lines.join('\n')}`,
    }));

    const tipBg = isDark ? '#181b21' : '#ffffff';
    const tipStroke = isDark ? '#343a46' : '#d0d0ca';

    marks.push(
      Plot.ruleX(
        tipData,
        Plot.pointerX({
          x: 'time',
          stroke: isDark ? 'rgba(255,255,255,0.22)' : 'rgba(0,0,0,0.18)',
          strokeDasharray: '2,2',
        }),
      ),
      Plot.tip(
        tipData,
        Plot.pointerX({
          x: 'time',
          y: 'y',
          title: 'label',
          fill: tipBg,
          stroke: tipStroke,
          fontSize: 11,
        }),
      ),
    );

    const chart = Plot.plot({
      width: Math.max(width || el.clientWidth || 480, 210),
      height: 200,
      marginLeft: 44,
      marginRight: 20,
      marginTop: 18,
      marginBottom: 32,
      style: {
        fontFamily: 'var(--font-sans)',
        fontSize: '11px',
        background: 'transparent',
        overflow: 'visible',
        color: fg,
      },
      x: {
        type: 'time',
        domain: [domainStart, domainEnd],
        ticks: Math.max(2, Math.floor(width / 90)),
        tickFormat: (date) =>
          date.toLocaleTimeString([], { hour12: false, hour: '2-digit', minute: '2-digit' }),
        label: null,
      },
      y: {
        label: t.nodes.percentAxis,
        domain: [0, 100],
      },
      color: {
        domain: seriesNames,
        range: SERIES_PALETTE,
        legend: true,
      },
      marks,
    });

    el.innerHTML = '';
    el.appendChild(chart);

    return () => {
      chart.remove();
    };
  }, [
    plotData,
    smoothedData,
    sampledAt,
    emaEnabled,
    points.length,
    range,
    seriesNames,
    theme,
    width,
    t.nodes.percentAxis,
  ]);

  return (
    <div aria-busy={loading} className="space-y-2.5 pt-2">
      <div className="flex items-center justify-between gap-2">
        <span className="text-[11px] font-medium text-[var(--text-secondary)]">
          {points.length > 0 &&
            t.nodes.lastSample +
              ' ' +
              new Date(points.at(-1)!.created_at * 1000).toLocaleTimeString([], { hour12: false })}
        </span>
        {(loading || failures > 0) && points.length > 0 && range !== Number(hours) && (
          <span className="ml-auto text-[11px] text-[var(--text-muted)]">
            {t.nodes.shownRange} {range}h
          </span>
        )}
        <Tabs value={hours} onValueChange={(v) => setHours(v as '1' | '6' | '24')}>
          <TabsList className="h-7">
            <TabsTrigger value="1" className="px-2 text-[10px]">
              1h
            </TabsTrigger>
            <TabsTrigger value="6" className="px-2 text-[10px]">
              6h
            </TabsTrigger>
            <TabsTrigger value="24" className="px-2 text-[10px]">
              24h
            </TabsTrigger>
          </TabsList>
        </Tabs>
      </div>

      {failures > 0 && (
        <p role="status" className="text-xs text-[var(--warning-text)]">
          {t.analytics.partialUsage} {failures}
        </p>
      )}
      {loading && !points.length ? (
        <LoadingState variant="chart" label={t.nodes.usageLoading} className="h-64" />
      ) : plotData.length === 0 && failures > 0 ? null : plotData.length === 0 ||
        sampledAt === undefined ? (
        <div className="rounded-lg border border-dashed border-[var(--border-hairline)] py-6 text-center text-[11px] text-[var(--text-muted)]">
          {plotData.length === 0 ? t.nodes.usageEmpty : t.nodes.usageClockMissing}
        </div>
      ) : (
        <div className="rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-canvas)] p-2.5">
          <div ref={containerRef} className="tarmac-plot w-full overflow-x-auto" />
        </div>
      )}
    </div>
  );
}
