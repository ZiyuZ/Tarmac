import { useMemo, useState } from 'react';
import { Maximize2 } from 'lucide-react';
import { useI18n } from '../i18n';
import { formatMetric } from '../utils';
import { MetricChart, type MetricSeries } from './MetricChart';
import { Card } from './ui/card';

interface Props {
  series: MetricSeries[];
  axis: string;
  decimals: number;
  smooth: boolean;
  onExpand: (name: string) => void;
}

// Shared x positions let the user inspect all cards at the same step without
// putting unrelated units on a single y-axis.
export function MetricGrid({ series, axis, decimals, smooth, onExpand }: Props) {
  const { t } = useI18n();
  const [cursor, setCursor] = useState<number | null>(null);
  const panels = useMemo(
    () =>
      series.map((line) => ({
        line,
        lines: [line],
        values: new Map(line.points.map((p) => [p.x, p.value])),
      })),
    [series],
  );
  const domain = useMemo<[number, number]>(() => {
    const low = Math.min(...series.map((s) => s.points[0].x));
    const high = Math.max(...series.map((s) => s.points.at(-1)!.x));
    return low === high ? [low - 1, high + 1] : [low, high];
  }, [series]);

  return (
    <div className="space-y-2" onPointerLeave={() => setCursor(null)}>
      <div className="sticky top-0 z-10 flex items-center justify-between bg-[var(--bg-surface)] py-1 text-[11px] tabular-nums text-[var(--text-muted)]">
        <span>{t.metrics.sharedAxis}</span>
        <span className="font-medium text-[var(--text-secondary)]">
          {smooth && 'EMA · '}
          {cursor === null ? t.metrics.latest : axis + ' ' + cursor}
        </span>
      </div>
      <div className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,17rem),1fr))] gap-2.5">
        {panels.map(({ line, lines, values }) => {
          const value = cursor === null ? line.points.at(-1)!.value : values.get(cursor);
          return (
            <Card
              key={line.name}
              className="min-w-0 overflow-hidden px-2 pb-1 pt-2 hover:border-[var(--border-strong)]"
            >
              <button
                type="button"
                title={t.metrics.expand + ' · ' + line.name}
                onClick={() => onExpand(line.name)}
                className="flex w-full cursor-pointer items-center gap-2 rounded-md px-1.5 py-1 text-xs hover:bg-[var(--bg-hover)]"
              >
                <span
                  className="size-2 shrink-0 rounded-full"
                  style={{ backgroundColor: line.color }}
                />
                <span className="truncate font-medium">{line.name}</span>
                <span className="ml-auto font-semibold tabular-nums">
                  {value === undefined ? '—' : formatMetric(value, decimals)}
                </span>
                <Maximize2 className="size-3 shrink-0 text-[var(--text-muted)]" />
              </button>
              <MetricChart
                series={lines}
                axis={axis}
                decimals={decimals}
                smooth={smooth}
                compact
                domain={domain}
                cursor={cursor}
                onCursor={setCursor}
              />
            </Card>
          );
        })}
      </div>
    </div>
  );
}
