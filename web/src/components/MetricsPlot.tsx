import { InfoTip } from './ui/InfoTip';
import { createPortal } from 'react-dom';
import { useCallback, useMemo, useState } from 'react';
import { ArrowLeft, ChartSpline, Grid2X2 } from 'lucide-react';
import { useI18n } from '../i18n';
import type { JobMetric } from '../types';
import { computeEMA, formatMetric } from '../utils';
import type { ChartPrefs } from '../hooks/useChartPrefs';
import { MetricFocus, useMetricFocus } from './MetricFocus';
import { SeriesLegend, SeriesPicker } from './SeriesLegend';
import { MetricGrid } from './MetricGrid';
import { bestObservation, metricGroups, preferSplit, trainingView } from './analytics/metrics';
import { MetricChart, palette, type MetricSeries } from './MetricChart';
import type { metricMatcher } from './analytics/metrics';
import { NoMatchingMetrics } from './MetricSearch';
import { MetricTable } from './MetricTable';
import { Hint } from './ui/tooltip';
import { Card } from './ui/card';
import { Tabs, TabsList, TabsTrigger } from './ui/tabs';

interface MetricsPlotProps {
  metricSlot: HTMLDivElement | null;
  matches: ReturnType<typeof metricMatcher>;
  hasSummary: boolean;
  metrics: JobMetric[];
  project: string;
  updatePrefs: (patch: Partial<ChartPrefs>) => void;
  prefs: ChartPrefs;
}

// Stable colors across group changes and hover previews.
const favorites = Symbol('favorites');
export function MetricsPlot({
  metricSlot,
  project,
  metrics,
  matches,
  hasSummary,
  prefs,
  updatePrefs,
}: MetricsPlotProps) {
  const { t } = useI18n();
  const { metricsView, metricDecimals, emaEnabled, emaAlpha } = prefs;
  const [group, setGroup] = useState<string | null | symbol>(null);
  const { focus, save } = useMetricFocus(project);
  const [pin, setPin] = useState<{ axis: string; x: number } | null>(null);
  const [selected, setSelected] = useState<string[]>([]);
  const [highlight, setHighlight] = useState<string | null>(null);
  const [expanded, setExpanded] = useState<string | null>(null);

  const { columns, observations, axis, formatX } = useMemo(
    () => trainingView(metrics, t.analytics.sample),
    [metrics, t.analytics.sample],
  );
  const results = useMemo(() => matches ? columns.filter(matches) : columns, [columns, matches]);
  const primary = results.find((c) => c.id === focus.primary?.id);
  const best = useMemo(
    () => primary && focus.primary && bestObservation(observations, primary.id, focus.primary.goal),
    [observations, primary, focus.primary],
  );
  const groups = useMemo(() => {
    const groups = new Map<string | symbol, typeof columns>(metricGroups(results));
    const starred = results.filter((c) => focus.favorites.includes(c.id));
    if (starred.length) groups.set(favorites, starred);
    return groups;
  }, [results, focus.favorites]);
  const activeGroup = group !== null && groups.has(group) ? group : null;
  const keys = activeGroup === null ? results : groups.get(activeGroup)!;
  const visibleColumns = useMemo(
    () => keys.map((c) => (focus.primary?.id === c.id ? { ...c, goal: focus.primary.goal } : c)),
    [keys, focus.primary],
  );
  const rows = useMemo(
    () =>
      keys === columns
        ? observations
        : observations.filter((row) => keys.some((c) => row.values.has(c.id))),
    [columns, keys, observations],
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
    const subset = visible.filter((s) => selected.includes(s.name));
    return subset.length ? subset : visible;
  }, [visible, selected]);
  const autoSplit = useMemo(() => preferSplit(visible), [visible]);
  const split = prefs.layout === 'auto' ? autoSplit : prefs.layout === 'split';
  const enlarged = useMemo(() => visible.filter((s) => s.name === expanded), [visible, expanded]);
  const reset = () => {
    setHighlight(null);
    setSelected([]);
    setExpanded(null);
  };
  if (matches && !results.length) return hasSummary ? null : <NoMatchingMetrics />;
  if (!metrics.length || !columns.length) {
    return (
      <Card className="border-dashed px-5 py-8 text-center text-xs">
        <div className="flex items-center justify-center gap-1">
          {t.metrics.emptyTitle}
          <InfoTip label={t.metrics.emptyTitle} text={t.metrics.emptyHint} />
        </div>
      </Card>
    );
  }

  const chart = metricsView === 'chart';
  const chartProps = {
    axis,
    formatX,
    decimals: metricDecimals,
    smooth: emaEnabled,
    pinned,
    onPin,
    bestX: best?.x,
  };
  return (
    <div className="min-w-0 space-y-2.5">
      {metricSlot &&
        createPortal(
          <div className="flex min-w-0 items-center gap-1">
            <MetricFocus columns={columns} focus={focus} save={save} />
          </div>,
          metricSlot,
        )}
      <div className="flex min-w-0 flex-wrap items-center gap-2 text-xs empty:hidden">
        {primary && best && (
          <Hint text={primary.name + ' · ' + best.values.get(primary.id)}>
            <button
              type="button"
              onClick={() => {
                setGroup(null);
                reset();
                onPin(best.x);
              }}
              className="cursor-pointer rounded-md bg-[var(--accent-soft)] px-2 py-1 font-medium tabular-nums text-[var(--accent)]"
            >
              {t.metrics.best} · {axis} {formatX(best.x)} ·{' '}
              {formatMetric(best.values.get(primary.id)!, metricDecimals, primary.key)}
            </button>
          </Hint>
        )}
        {pinned !== null && (
          <button
            type="button"
            className="cursor-pointer rounded-md bg-[var(--bg-subtle)] px-2 py-1 tabular-nums"
            onClick={() => setPin(null)}
            aria-label={t.metrics.unpin}
          >
            {axis} {formatX(pinned)} ×
          </button>
        )}
        {groups.size > 0 && (
          <div className="flex min-w-0 flex-wrap gap-1" role="group" aria-label={t.metrics.groups}>
            {[null, ...groups.keys()].map((name) => (
              <button
                type="button"
                key={typeof name === 'symbol' ? 'favorites' : JSON.stringify(name)}
                aria-pressed={activeGroup === name}
                onClick={() => {
                  setGroup(name);
                  reset();
                }}
                className="inline-flex min-w-0 cursor-pointer items-center gap-1.5 rounded-md px-2 py-1 text-xs font-medium text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] aria-pressed:bg-[var(--accent-soft)] aria-pressed:text-[var(--accent)]"
              >
                <span className="truncate">
                  {name === null
                    ? t.metrics.allSeries
                    : typeof name === 'symbol'
                      ? '★ ' + t.metrics.favorites
                      : name || t.metrics.other}
                </span>
                <span className="text-[10px] tabular-nums opacity-75">
                  {name === null ? results.length : groups.get(name)!.length}
                </span>
              </button>
            ))}
          </div>
        )}
        {chart && results.length > 1 && (
          <Tabs
            className="ml-auto"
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
      {!chart ? (
        (() => {
          const phases = activeGroup === null ? [...new Set(visibleColumns.map((c) => c.phase))] : [];
          if (phases.length > 1) {
            return (
              <div className="space-y-3">
                {phases.map((phase) => {
                  const phaseCols = visibleColumns.filter((c) => c.phase === phase);
                  const phaseRows = rows.filter((row) => phaseCols.some((c) => row.values.has(c.id)));
                  if (!phaseRows.length) return null;
                  return (
                    <div key={phase} className="space-y-1.5">
                      <div className="flex items-center gap-2 text-[11px] font-medium text-[var(--text-secondary)]">
                        <span className="rounded bg-[var(--bg-subtle)] px-1.5 py-0.5 font-mono">
                          {phase || t.metrics.other}
                        </span>
                        <span className="tabular-nums text-[var(--text-muted)]">
                          {phaseRows.length} × {phaseCols.length}
                        </span>
                      </div>
                      <MetricTable rows={phaseRows} columns={phaseCols} {...chartProps} />
                    </div>
                  );
                })}
              </div>
            );
          }
          return <MetricTable rows={rows} columns={visibleColumns} {...chartProps} />;
        })()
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
          <div className="flex items-start justify-between gap-1">
            <SeriesLegend items={filtered} onFocusChange={setHighlight} />
            <SeriesPicker
              names={visible.map((s) => s.name)}
              selected={filtered.map((s) => s.name)}
              onChange={setSelected}
            />
          </div>
          <MetricChart {...chartProps} series={filtered} highlight={highlight} />
        </Card>
      )}
    </div>
  );
}
