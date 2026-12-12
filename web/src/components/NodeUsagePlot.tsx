import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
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
import { SeriesLegend } from './SeriesLegend';

const SERIES_PALETTE = [
  '#0072B2', // CPU %
  '#009E73', // RAM %
  '#D55E00', // GPU Util %
  '#CC79A7', // VRAM %
];
const TIP_WIDTH = 168;

type NodeUsagePlotProps = { theme: Theme } & (
  { nodeId: string; clusterIds?: never } | { nodeId?: never; clusterIds: string[] }
);

interface UsageSample {
  time: Date;
  values: number[];
}

interface UsageTip {
  left: number;
  time: Date;
  rows: { name: string; color: string; value?: number }[];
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
  const chartLabel = isCluster ? t.analytics.trend : t.nodes.usageHistory;
  const containerRef = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  const [tip, setTip] = useState<UsageTip | null>(null);
  const focused = useRef<string | null>(null);
  const updateFocus = useRef<(() => void) | null>(null);
  const onFocusChange = useCallback((name: string | null) => {
    focused.current = name;
    updateFocus.current?.();
  }, []);
  const hasChart = points.length > 0 && sampledAt !== undefined;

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
  }, [hasChart]);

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

  const { series, samples } = useMemo(() => {
    // Keep one timestamp per sample so pointer moves only need to update
    // the crosshair. Missing GPU samples do not enter the smoothing window.
    const samples: UsageSample[] = points.map((p) => {
      const ram = p.mem_total_mb > 0 ? Math.min(100, (p.mem_used_mb / p.mem_total_mb) * 100) : 0;
      const values = [p.cpu_percent, ram];
      if (p.vram_total_mb > 0 || p.gpu_util_avg > 0) {
        const vram =
          p.vram_total_mb > 0 ? Math.min(100, (p.vram_used_mb / p.vram_total_mb) * 100) : 0;
        values.push(p.gpu_util_avg, vram);
      }
      return { time: new Date(p.created_at * 1000), values };
    });
    const names = [t.nodes.cpu, t.nodes.ram, t.nodes.gpuUtil, t.nodes.vram];
    const series = names.flatMap((name, index) => {
      const present = samples.filter((sample) => sample.values[index] !== undefined);
      if (!present.length) return [];
      const raw = present.map((sample) => sample.values[index]);
      const display = emaEnabled ? computeEMA(raw, emaAlpha) : raw;
      const data = present.map((sample, i) => {
        sample.values[index] = display[i];
        return { time: sample.time, raw: raw[i], value: display[i] };
      });
      return [{ name, index, color: SERIES_PALETTE[index], data }];
    });
    return { series, samples };
  }, [points, emaEnabled, emaAlpha, t.nodes]);

  useLayoutEffect(() => {
    const el = containerRef.current;
    if (!el || !width || !series.length || sampledAt === undefined) return;

    const isDark = theme === 'dark';
    const fg = isDark ? '#d1d5db' : '#374151';
    const gridColor = isDark ? 'rgba(255,255,255,0.08)' : 'rgba(0,0,0,0.07)';
    const domainStart = new Date((sampledAt - range * 3600) * 1000);
    const domainEnd = new Date(sampledAt * 1000);
    const marks: Plot.Markish[] = [
      Plot.gridY({ stroke: gridColor, strokeDasharray: '2,3' }),
      Plot.gridX({ stroke: gridColor, strokeDasharray: '2,3' }),
    ];

    for (const { data, index, color } of series) {
      const style = { x: 'time', stroke: color, className: 'usage-series-' + index };
      if (emaEnabled) {
        marks.push(Plot.lineY(data, { ...style, y: 'raw', strokeWidth: 1, strokeOpacity: 0.22 }));
      }
      marks.push(Plot.lineY(data, { ...style, y: 'value', strokeWidth: 1.75 }));
      if (samples.length <= 100) {
        marks.push(
          Plot.dot(data, {
            ...style,
            y: 'value',
            r: 2.5,
            fill: color,
            stroke: 'var(--bg-surface)',
            strokeWidth: 1,
          }),
        );
      }
    }

    marks.push(
      Plot.ruleX(
        samples,
        Plot.pointerX({
          x: 'time',
          stroke: isDark ? 'rgba(255,255,255,0.22)' : 'rgba(0,0,0,0.18)',
          strokeDasharray: '2,2',
        }),
      ),
    );

    const chart = Plot.plot({
      ariaLabel: chartLabel,
      width: Math.max(width, 210),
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
      marks,
    });

    const x = chart.scale('x')!;
    const groups = series.map(({ index, name }) => ({
      name,
      marks: chart.querySelectorAll<SVGElement>('.usage-series-' + index),
    }));
    const showTip = () => {
      const sample = chart.value as UsageSample | null;
      if (!sample) {
        setTip(null);
        return;
      }
      const px = x.apply(sample.time);
      const rows = series.flatMap(({ name, color, index }) => {
        if (focused.current ? focused.current !== name : sample.values[index] === undefined)
          return [];
        return [{ name, color, value: sample.values[index] }];
      });
      const left = px > width / 2 ? px - TIP_WIDTH - 12 : px + 12;
      setTip({
        time: sample.time,
        left: Math.max(0, Math.min(width - TIP_WIDTH, left)),
        rows,
      });
    };

    // Apply legend changes directly to the original SVG groups. Neither
    // pointer movement nor a tap on the legend rebuilds Plot or the EMA.
    updateFocus.current = () => {
      if (!groups.some((group) => group.name === focused.current)) focused.current = null;
      for (const { name, marks } of groups) {
        const dim = focused.current && name !== focused.current;
        marks.forEach((mark) => {
          mark.style.opacity = dim ? '0.15' : '1';
        });
      }
      showTip();
    };
    chart.addEventListener('input', showTip);
    el.replaceChildren(chart);
    updateFocus.current();

    return () => {
      updateFocus.current = null;
      chart.removeEventListener('input', showTip);
      chart.remove();
    };
  }, [
    series,
    samples,
    sampledAt,
    emaEnabled,
    range,
    theme,
    width,
    t.nodes.percentAxis,
    chartLabel,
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
      ) : !points.length && failures > 0 ? null : !hasChart ? (
        <div className="rounded-lg border border-dashed border-[var(--border-hairline)] py-6 text-center text-[11px] text-[var(--text-muted)]">
          {!points.length ? t.nodes.usageEmpty : t.nodes.usageClockMissing}
        </div>
      ) : (
        <div className="rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-canvas)] p-2.5">
          <SeriesLegend items={series} onFocusChange={onFocusChange} />
          <div className="relative">
            <div ref={containerRef} className="tarmac-plot w-full overflow-x-auto" />
            {tip && (
              <div
                role="tooltip"
                style={{ left: tip.left, width: TIP_WIDTH }}
                className="pointer-events-none absolute top-3 z-10 max-w-full space-y-1 rounded-lg border border-[var(--border-strong)] bg-[var(--bg-surface)] px-2.5 py-2 text-[11px] tabular-nums shadow-md"
              >
                <div className="font-medium">
                  {tip.time.toLocaleTimeString([], { hour12: false })}
                  {emaEnabled && ' · EMA'}
                </div>
                {tip.rows.map(({ name, color, value }) => (
                  <div key={name} className="flex items-center gap-2 text-[var(--text-secondary)]">
                    <span
                      className="size-2 shrink-0 rounded-full"
                      style={{ backgroundColor: color }}
                    />
                    <span className="truncate">{name}</span>
                    <strong className="ml-auto text-[var(--text-primary)]">
                      {value === undefined ? '—' : value.toFixed(1) + '%'}
                    </strong>
                  </div>
                ))}
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
