import { useCallback, useMemo, useState } from 'react';
import { ArrowLeft, ChartSpline, Grid2X2 } from 'lucide-react';
import { useI18n } from '../i18n';
import type { JobMetric } from '../types';
import { computeEMA, formatMetric } from '../utils';
import type { ChartPrefs } from '../hooks/useChartPrefs';
import { MetricFocus, useMetricFocus } from './MetricFocus';
import { MetricGrid } from './MetricGrid';
import { bestObservation, metricGroups, preferSplit, trainingView } from './analytics/metrics';
import { MetricChart, palette, type MetricSeries } from './MetricChart';
import { MetricTable } from './MetricTable';
import { Card } from './ui/card';
import { Tabs, TabsList, TabsTrigger } from './ui/tabs';

interface MetricsPlotProps {
  metrics: JobMetric[];
  project: string;
  updatePrefs: (patch: Partial<ChartPrefs>) => void;
  prefs: ChartPrefs;
}

// Stable colors across group changes and hover previews.
const favorites = Symbol('favorites');
export function MetricsPlot({ project, metrics, prefs, updatePrefs }: MetricsPlotProps) {
  const { t } = useI18n();
  const { metricsView, metricDecimals, emaEnabled, emaAlpha } = prefs;
  const [group, setGroup] = useState<string | null | symbol>(null);
  const { focus, save } = useMetricFocus(project);
  const [pin, setPin] = useState<{ axis: string; x: number } | null>(null);
  const [selected, setSelected] = useState<string[]>([]);
  const [preview, setPreview] = useState<string | null>(null);
  const [expanded, setExpanded] = useState<string | null>(null);

  const { columns, observations, axis } = useMemo(
    () => trainingView(metrics, t.analytics.sample),
    [metrics, t.analytics.sample],
  );
  const primary = columns.find((c) => c.id === focus.primary?.id);
  const best = useMemo(
    () => primary && focus.primary && bestObservation(observations, primary.id, focus.primary.goal),
    [observations, primary, focus.primary],
  );
  const groups = useMemo(() => {
    const groups = new Map<string | symbol, typeof columns>(metricGroups(columns));
    const starred = columns.filter((c) => focus.favorites.includes(c.id));
    if (starred.length) groups.set(favorites, starred);
    return groups;
  }, [columns, focus.favorites]);
  const activeGroup = group !== null && groups.has(group) ? group : null;
  const keys = activeGroup === null ? columns : groups.get(activeGroup)!;
  const visibleColumns = useMemo(
    () => keys.map((c) => (focus.primary?.id === c.id ? { ...c, goal: focus.primary.goal } : c)),
    [keys, focus.primary],
  );
  const rows = useMemo(
    () =>
      activeGroup === null
        ? observations
        : observations.filter((row) => keys.some((c) => row.values.has(c.id))),
    [activeGroup, keys, observations],
  );
  const pinned = pin?.axis === axis && rows.some((row) => row.x === pin.x) ? pin.x : null;
  const onPin = useCallback(
    (x: number) => setPin((prev) => (prev?.axis === axis && prev.x === x ? null : { axis, x })),
    [axis],
  );

  const visible = useMemo(() => {
    if (metricsView === 'table') return [];
    return keys.map((column): MetricSeries => {
      const points = observations.flatMap(({ x, detail, values }) => {
        const raw = values.get(column.id);
        return raw === undefined ? [] : [{ x, raw, detail }];
      });
      const ema = emaEnabled
        ? computeEMA(
            points.map((p) => p.raw),
            emaAlpha,
          )
        : null;
      return {
        name: column.name,
        color: palette[columns.indexOf(column) % palette.length],
        points: points.map((p, i) => ({ ...p, value: ema?.[i] ?? p.raw })),
      };
    });
  }, [keys, columns, observations, metricsView, emaAlpha, emaEnabled]);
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
  const chartProps = {
    axis,
    decimals: metricDecimals,
    smooth: emaEnabled,
    pinned,
    onPin,
    bestX: best?.x,
  };
  return (
    <div className="min-w-0 space-y-2.5">
      <div className="flex min-w-0 flex-wrap items-center gap-2 text-xs">
        <MetricFocus columns={columns} focus={focus} save={save} />
        {primary && best && (
          <button
            type="button"
            onClick={() => {
              setGroup(null);
              reset();
              onPin(best.x);
            }}
            className="cursor-pointer rounded-md bg-[var(--accent-soft)] px-2 py-1 font-medium tabular-nums text-[var(--accent)]"
            title={String(best.values.get(primary.id))}
          >
            {t.metrics.best} · {axis} {best.x} ·{' '}
            {formatMetric(best.values.get(primary.id)!, metricDecimals)}
          </button>
        )}
        {pinned !== null && (
          <button
            type="button"
            className="cursor-pointer rounded-md bg-[var(--bg-subtle)] px-2 py-1 tabular-nums"
            onClick={() => setPin(null)}
            aria-label={t.metrics.unpin}
          >
            {axis} {pinned} ×
          </button>
        )}
      </div>
      {(groups.size > 0 || (chart && columns.length > 1)) && (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex min-w-0 flex-wrap gap-1" role="group" aria-label={t.metrics.groups}>
            {groups.size > 0 &&
              [null, ...groups.keys()].map((name) => (
                <button
                  type="button"
                  key={typeof name === 'symbol' ? 'favorites' : JSON.stringify(name)}
                  aria-pressed={activeGroup === name}
                  onClick={() => {
                    setGroup(name);
                    reset();
                  }}
                  className="inline-flex min-w-0 cursor-pointer items-center gap-1.5 rounded-md px-2 py-1 text-xs font-medium text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] aria-pressed:bg-[var(--accent-soft)] aria-pressed:text-blue-700 dark:aria-pressed:text-blue-300"
                >
                  <span className="truncate">
                    {name === null
                      ? t.metrics.allSeries
                      : typeof name === 'symbol'
                        ? '★ ' + t.metrics.favorites
                        : name || t.metrics.other}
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
        <MetricTable rows={rows} columns={visibleColumns} {...chartProps} />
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
        </Card>
      )}
    </div>
  );
}
