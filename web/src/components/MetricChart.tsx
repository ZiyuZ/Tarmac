import { useEffect, useRef, useState } from 'react';
import { formatMetric } from '../utils';
import * as Plot from '@observablehq/plot';

export interface MetricSeries {
  name: string;
  key: string;
  color: string;
  points: { x: number; value: number; raw: number }[];
}

interface Props {
  series: MetricSeries[];
  axis: string;
  decimals: number;
  compact?: boolean;
  domain?: [number, number];
  onCursor?: (x: number | null) => void;
  cursor?: number | null;
  smooth: boolean;
}
interface Tip {
  left: number;
  top: number;
  label: string;
  x: number;
  value: number;
}

export function MetricChart({
  series,
  axis,
  decimals,
  compact,
  smooth,
  domain,
  cursor,
  onCursor,
}: Props) {
  const ref = useRef<HTMLDivElement>(null);
  const [xScale, setXScale] = useState<Plot.Scale>();
  const [tip, setTip] = useState<Tip | null>(null);

  useEffect(() => {
    const host = ref.current;
    if (!host) return;
    const height = compact ? 158 : 290;
    let previousWidth = 0;
    const observer = new ResizeObserver(([entry]) => {
      const width = Math.floor(entry.contentRect.width);
      if (!width || previousWidth === width) return;
      previousWidth = width;
      setTip(null);

      const wholeSteps = series.every((s) => s.points.every((p) => Number.isInteger(p.x)));
      const marks: Plot.Markish[] = [
        Plot.gridY({ stroke: 'currentColor', strokeOpacity: 0.13, strokeDasharray: '3,3' }),
      ];
      for (const [i, line] of series.entries()) {
        const style = { x: 'x', stroke: line.color, className: 'curve-' + i };
        if (smooth) {
          marks.push(
            Plot.lineY(line.points, { ...style, y: 'raw', strokeOpacity: 0.2, strokeWidth: 1 }),
          );
        }
        marks.push(
          Plot.lineY(line.points, { ...style, y: 'value', strokeWidth: compact ? 1.7 : 2 }),
        );
        if (line.points.length < 48) {
          marks.push(
            Plot.dot(line.points, {
              x: 'x',
              y: 'value',
              className: style.className,
              r: compact ? 2 : 2.6,
              fill: line.color,
              stroke: 'var(--bg-surface)',
              strokeWidth: 1,
            }),
          );
        }
      }
      const data = series.flatMap((line, i) => line.points.map((point) => ({ ...point, i })));
      const pointer = compact ? Plot.pointerX : Plot.pointer;
      marks.push(
        Plot.dot(
          data,
          pointer({
            x: 'x',
            y: 'value',
            fill: 'var(--text-primary)',
            r: 4,
            stroke: 'var(--bg-surface)',
            strokeWidth: 1.5,
            maxRadius: 40,
          }),
        ),
      );
      const chart = Plot.plot({
        width,
        height,
        marginTop: 14,
        marginBottom: 30,
        marginLeft: 63,
        marginRight: 18,
        ariaLabel: series.map((s) => s.name).join(', '),
        style: {
          fontFamily: 'var(--font-sans)',
          fontSize: compact ? '10.5px' : '11.5px',
          background: 'transparent',
          color: 'var(--text-secondary)',
        },
        x: {
          domain,
          ticks: Math.max(2, Math.floor((width - 70) / 58)),
          tickSize: 0,
          tickPadding: 10,
          label: null,
          line: true,
          inset: 5,
          tickFormat: (d: number) => (wholeSteps && !Number.isInteger(d) ? '' : String(d)),
        },
        y: {
          ticks: compact ? 4 : 6,
          label: null,
          nice: true,
          tickSize: 0,
          tickPadding: 8,
          // Axis ticks must remain distinct even when the table uses low precision.
          tickFormat: (n: number) => {
            const label = String(n);
            return label.length <= 9 ? label : n.toExponential(2);
          },
        },
        marks,
      });

      // Keep the tooltip inside the panel even with long names and many series.
      if (compact) setXScale(chart.scale('x'));
      const paths = series.map((_, i) => chart.querySelectorAll<SVGElement>('.curve-' + i));
      chart.addEventListener('input', () => {
        const point = chart.value as (typeof data)[number] | null;
        if (onCursor) {
          onCursor(point?.x ?? null);
          return;
        }
        paths.forEach((group, i) =>
          group.forEach((el) => {
            el.style.opacity = !point || point.i === i ? '1' : '0.18';
          }),
        );
        if (!point) {
          setTip(null);
          return;
        }
        const x = chart.scale('x')!.apply(point.x);
        const y = chart.scale('y')!.apply(point.value);
        setTip({
          label: series[point.i].name + (smooth ? ' · EMA' : ''),
          x: point.x,
          value: point.value,
          left: Math.min(Math.max(0, x - 80), Math.max(0, width - 164)),
          top: y < 75 ? y + 9 : y - 65,
        });
      });
      host.replaceChildren(chart);
    });
    observer.observe(host);
    return () => {
      observer.disconnect();
      host.replaceChildren();
    };
  }, [series, compact, smooth, domain, onCursor]);

  return (
    <div className="relative min-w-0 tabular-nums">
      <div ref={ref} className={compact ? 'tarmac-plot h-[158px]' : 'tarmac-plot h-[290px]'} />
      {xScale && cursor != null && (
        <span
          className="pointer-events-none absolute top-3 bottom-7 border-l border-dashed border-[var(--text-muted)]"
          style={{ left: xScale.apply(cursor) }}
        />
      )}
      {tip && (
        <div
          role="tooltip"
          style={{ left: tip.left, top: tip.top }}
          className="pointer-events-none absolute z-10 w-[164px] max-w-full rounded-lg border border-[var(--border-strong)] bg-[var(--bg-surface)] px-2.5 py-1.5 text-[11px] shadow-md"
        >
          <div className="truncate font-medium">{tip.label}</div>
          <div className="flex justify-between gap-2 text-[var(--text-secondary)]">
            <span>
              {axis} {tip.x}
            </span>
            <strong className="text-[var(--text-primary)]">
              {formatMetric(tip.value, decimals)}
            </strong>
          </div>
        </div>
      )}
    </div>
  );
}
