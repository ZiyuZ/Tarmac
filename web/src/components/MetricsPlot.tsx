import { useMemo, useState } from 'react';
import { ArrowLeft, ChartSpline, Grid2X2 } from 'lucide-react';
import { useI18n } from '../i18n';
import type { JobMetric } from '../types';
import { computeEMA } from '../utils';
import type { ChartPrefs } from '../hooks/useChartPrefs';
import { MetricGrid } from './MetricGrid';
import { metricLayout, preferSplit } from './analytics/metrics';
import { MetricChart, type MetricSeries } from './MetricChart';
import { MetricTable } from './MetricTable';
import { Card } from './ui/card';
import { Tabs, TabsList, TabsTrigger } from './ui/tabs';

interface MetricsPlotProps {
  metrics: JobMetric[];
  updatePrefs: (patch: Partial<ChartPrefs>) => void;
  prefs: ChartPrefs;
}

// Stable colors across group changes and hover previews.
const palette = [
  '#3784df',
  '#dd7534',
  '#14a083',
  '#9b72e5',
  '#df568d',
  '#0798af',
  '#ba9515',
  '#d05b54',
  '#779e36',
  '#6682b7',
  '#b66db9',
  '#bd7953',
  '#579b9a',
];

export function MetricsPlot({ metrics, prefs, updatePrefs }: MetricsPlotProps) {
  const { t } = useI18n();
  const { metricsView, stepLabel, metricDecimals, emaEnabled, emaAlpha } = prefs;
  const [group, setGroup] = useState<string | null>(null);
  const [selected, setSelected] = useState<string[]>([]);
  const [preview, setPreview] = useState<string | null>(null);
  const [expanded, setExpanded] = useState<string | null>(null);

  const { columns, groups, axis, samples } = useMemo(
    () => metricLayout(metrics, stepLabel, t.analytics.sample),
    [metrics, stepLabel, t.analytics.sample],
  );
  const activeGroup = group !== null && groups.has(group) ? group : null;
  const keys = activeGroup === null ? columns : groups.get(activeGroup)!;
  const rows = useMemo(
    () =>
      activeGroup === null
        ? samples
        : samples.filter((row) => keys.some((key) => row.metrics[key] !== undefined)),
    [activeGroup, samples, keys],
  );

  const series = useMemo(() => {
    const curves: MetricSeries[] = [];
    if (metricsView === 'table') return curves;
    for (const key of columns) {
      const pointsByPhase = new Map<string, { x: number; raw: number }[]>();
      samples.forEach((row) => {
        const raw = row.metrics[key];
        if (!Number.isFinite(raw)) return;
        const phase = row.phase || 'train';
        const points = pointsByPhase.get(phase) ?? [];
        points.push({ x: row.step, raw });
        pointsByPhase.set(phase, points);
      });
      for (const [phase, points] of pointsByPhase) {
        points.sort((a, b) => a.x - b.x);
        const name = pointsByPhase.size > 1 ? phase + ' · ' + key : key;
        const ema = emaEnabled
          ? computeEMA(
              points.map((p) => p.raw),
              emaAlpha,
            )
          : null;
        const color = palette[curves.length % palette.length];
        curves.push({
          key,
          name,
          color,
          points: points.map((p, i) => ({ ...p, value: ema?.[i] ?? p.raw })),
        });
      }
    }
    return curves;
  }, [metricsView, samples, columns, emaEnabled, emaAlpha]);

  const visible = useMemo(() => series.filter((s) => keys.includes(s.key)), [series, keys]);
  const filtered = useMemo(() => {
    const subset = visible.filter((s) =>
      preview ? s.name === preview : selected.includes(s.name),
    );
    return subset.length ? subset : visible;
  }, [visible, selected, preview]);
  const autoSplit = useMemo(() => preferSplit(visible), [visible]);
  const split = prefs.layout === 'auto' ? autoSplit : prefs.layout === 'split';
  const enlarged = useMemo(() => visible.filter((s) => s.name === expanded), [visible, expanded]);
  const reset = () => {
    setPreview(null);
    setSelected([]);
    setExpanded(null);
  };
  function choose(name: string) {
    setSelected((current) =>
      current.includes(name) ? current.filter((k) => k !== name) : [...current, name],
    );
    setPreview(null);
  }

  if (!metrics.length || !columns.length) {
    return (
      <Card className="border-dashed px-5 py-8 text-center text-xs">
        <p>{t.metrics.emptyTitle}</p>
        <p className="mt-1 break-words text-[11px] text-[var(--text-muted)]">
          {t.metrics.emptyHint}
        </p>
      </Card>
    );
  }

  const chart = metricsView === 'chart';
  const chartProps = { axis, decimals: metricDecimals, smooth: emaEnabled };
  return (
    <div className="min-w-0 space-y-2.5">
      {(groups.size > 1 || (chart && columns.length > 1)) && (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex min-w-0 flex-wrap gap-1" role="group" aria-label={t.metrics.groups}>
            {groups.size > 1 &&
              [null, ...groups.keys()].map((name) => (
                <button
                  type="button"
                  key={JSON.stringify(name)}
                  aria-pressed={activeGroup === name}
                  onClick={() => {
                    setGroup(name);
                    reset();
                  }}
                  className="inline-flex min-w-0 cursor-pointer items-center gap-1.5 rounded-md px-2 py-1 text-xs font-medium text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] aria-pressed:bg-[var(--accent-soft)] aria-pressed:text-blue-700 dark:aria-pressed:text-blue-300"
                >
                  <span className="truncate">
                    {name === null ? t.metrics.allSeries : name || t.metrics.other}
                  </span>
                  <span className="text-[10px] tabular-nums opacity-75">
                    {name === null ? columns.length : groups.get(name)!.length}
                  </span>
                </button>
              ))}
          </div>
          {chart && columns.length > 1 && (
            <Tabs
              value={prefs.layout}
              onValueChange={(v) => {
                updatePrefs({ layout: v as ChartPrefs['layout'] });
                reset();
              }}
            >
              <TabsList aria-label={t.metrics.layout} className="h-7">
                <TabsTrigger value="auto" className="px-2 text-[11px]">
                  {t.metrics.auto}
                </TabsTrigger>
                <TabsTrigger value="overlay" className="px-2 text-[11px]">
                  <ChartSpline className="size-3.5" />
                  {t.metrics.overlap}
                </TabsTrigger>
                <TabsTrigger value="split" className="px-2 text-[11px]">
                  <Grid2X2 className="size-3.5" />
                  {t.metrics.split}
                </TabsTrigger>
              </TabsList>
            </Tabs>
          )}
        </div>
      )}
      {!chart ? (
        <MetricTable rows={rows} keys={keys} axis={axis} decimals={metricDecimals} />
      ) : enlarged.length ? (
        <Card className="min-w-0 overflow-hidden p-2.5">
          <button
            type="button"
            onClick={reset}
            className="flex max-w-full cursor-pointer items-center gap-2 rounded px-2 py-1 text-xs text-[var(--text-secondary)] hover:bg-[var(--bg-hover)]"
          >
            <ArrowLeft className="size-3.5 shrink-0" />
            <span className="shrink-0">{t.metrics.back}</span>
            <span className="truncate font-semibold text-[var(--text-primary)]">{expanded}</span>
          </button>
          <MetricChart {...chartProps} series={enlarged} />
          <div className="text-center text-[11px] text-[var(--text-muted)]">{axis}</div>
        </Card>
      ) : split && visible.length > 1 ? (
        <MetricGrid {...chartProps} series={visible} onExpand={setExpanded} />
      ) : (
        <Card className="min-w-0 overflow-hidden p-2.5">
          <div
            className="flex max-h-[13rem] flex-wrap gap-1 overflow-y-auto pb-1"
            role="group"
            aria-label={t.metrics.solo}
          >
            {visible.map((line) => (
              <button
                type="button"
                key={line.name}
                aria-pressed={selected.includes(line.name)}
                title={line.name + ' · ' + t.metrics.solo}
                onPointerEnter={(e) => {
                  if (e.pointerType === 'mouse') setPreview(line.name);
                }}
                onPointerLeave={() => setPreview(null)}
                onFocus={(e) => {
                  if (e.currentTarget.matches(':focus-visible')) setPreview(line.name);
                }}
                onBlur={() => setPreview(null)}
                onClick={() => choose(line.name)}
                className={`inline-flex min-w-0 cursor-pointer items-center gap-1.5 rounded-md px-2 py-1 text-[11.5px] font-medium hover:bg-[var(--bg-hover)] aria-pressed:bg-[var(--bg-subtle)] aria-pressed:ring-1 aria-pressed:ring-inset aria-pressed:ring-[var(--border-strong)] ${filtered.includes(line) ? 'text-[var(--text-primary)]' : 'text-[var(--text-muted)] opacity-60'}`}
              >
                <span
                  className="h-0.5 w-3 shrink-0 rounded-full"
                  style={{ backgroundColor: line.color }}
                />
                <span className="truncate">{line.name}</span>
              </button>
            ))}
            {selected.length > 0 && (
              <button
                type="button"
                onClick={reset}
                className="cursor-pointer px-2 text-[11px] text-[var(--accent)]"
              >
                {t.metrics.reset}
              </button>
            )}
          </div>
          <MetricChart {...chartProps} series={filtered} />
          <div className="text-center text-[11px] font-medium text-[var(--text-muted)]">{axis}</div>
        </Card>
      )}
    </div>
  );
}
