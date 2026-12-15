import { Hint } from './ui/tooltip';
import { useMemo, useState } from 'react';
import { Maximize2 } from 'lucide-react';
import { useI18n } from '../i18n';
import { formatMetric } from '../utils';
import { MetricChart, type MetricSeries } from './MetricChart';
import { Card } from './ui/card';

interface Props {
  series: MetricSeries[];
  axis: string;
  formatX: (x: number) => string;
  decimals: number;
  smooth: boolean;
  pinned: number | null;
  bestX?: number;
  onPin: (x: number) => void;
  onExpand: (name: string) => void;
}

// Shared x positions let the user inspect all cards at the same step without
// putting unrelated units on a single y-axis.
export function MetricGrid({
  series,
  axis,
  formatX,
  decimals,
  smooth,
  onExpand,
  pinned,
  bestX,
  onPin,
}: Props) {
  const { t } = useI18n();
  const [hover, setCursor] = useState<number | null>(null);
  const cursor = hover ?? pinned;
  const panels = useMemo(
    () =>
      series.map((line) => ({
        line,
        lines: [line],
        values: new Map(line.points.map((p) => [p.x, p])),
      })),
    [series],
  );
  const domain = useMemo<[number, number]>(() => {
    const low = Math.min(...series.map((s) => s.points[0].x));
    const high = Math.max(...series.map((s) => s.points.at(-1)!.x));
    return low === high ? [low - 1, high + 1] : [low, high];
  }, [series]);

  const detail =
    cursor === null
      ? ''
      : panels.find((panel) => panel.values.has(cursor))?.values.get(cursor)?.detail;
  return (
    <div className="space-y-2" onPointerLeave={() => setCursor(null)}>
      <div className="sticky top-0 z-10 flex items-center justify-between bg-[var(--bg-surface)] py-1 text-[11px] tabular-nums text-[var(--text-muted)]">
        <span>
          {cursor === null ? axis + ' · ' + t.metrics.sharedAxis : detail || t.metrics.sharedAxis}
        </span>
        <span className="font-medium text-[var(--text-secondary)]">
          {smooth && 'EMA · '}
          {cursor === null ? t.metrics.latest : axis + ' ' + formatX(cursor)}
        </span>
      </div>
      <div className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,17rem),1fr))] gap-2.5">
        {panels.map(({ line, lines, values }) => {
          const point = cursor === null ? line.points.at(-1) : values.get(cursor);
          const value = point?.value;
          const label = t.metrics.expand + ' · ' + line.name;
          const hint = point ? label + ' · ' + t.metrics.rawValue + ' ' + point.raw : label;
          return (
            <Card
              key={line.name}
              className="min-w-0 overflow-hidden px-2 pb-1 pt-2 hover:border-[var(--border-strong)]"
            >
              <Hint text={hint}>
                <button
                  type="button"
                  aria-label={hint}
                  onClick={() => onExpand(line.name)}
                  className="flex w-full cursor-pointer items-center gap-2 rounded-md px-1.5 py-1 text-xs hover:bg-[var(--bg-hover)]"
                >
                  <span
                    className="size-2 shrink-0 rounded-full"
                    style={{ backgroundColor: line.color }}
                  />
                  <span className="truncate font-medium">{line.name}</span>
                  <span className="ml-auto font-semibold tabular-nums">
                    {value === undefined
                      ? '—'
                      : formatMetric(value, cursor === null ? decimals : 6)}
                  </span>
                  <Maximize2 className="size-3 shrink-0 text-[var(--text-muted)]" />
                </button>
              </Hint>
              <MetricChart
                series={lines}
                axis={axis}
                formatX={formatX}
                smooth={smooth}
                compact
                domain={domain}
                cursor={cursor}
                pinned={pinned}
                onPin={onPin}
                bestX={bestX}
                onCursor={setCursor}
              />
            </Card>
          );
        })}
      </div>
    </div>
  );
}
