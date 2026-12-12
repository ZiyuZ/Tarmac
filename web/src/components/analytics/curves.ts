import type { JobMetric } from '../../types';

export interface Point {
  jobId: string;
  name: string;
  phase: string;
  step?: number;
  sample: number;
  value: number;
  timestamp: number;
  outlier: boolean;
}

function quantile(sorted: number[], q: number) {
  const position = (sorted.length - 1) * q;
  const lower = Math.floor(position);
  const fraction = position - lower;
  return sorted[lower] * (1 - fraction) + sorted[Math.ceil(position)] * fraction;
}

// Look for unusual observations within each job and phase independently.
// The summary and final results have no place on a training trajectory.
export function curvePoints(jobId: string, name: string, entries: JobMetric[], metric: string) {
  const series = new Map<string, Point[]>();
  for (const entry of entries) {
    const phase = entry.phase?.trim().toLowerCase() || 'train';
    const value = entry.metrics?.[metric];
    if ((phase !== 'train' && phase !== 'val') || !Number.isFinite(value)) continue;
    const points = series.get(phase) ?? [];
    points.push({
      jobId,
      name,
      phase,
      step: entry.step,
      value,
      timestamp: entry.created_at,
      sample: points.length + 1,
      outlier: false,
    });
    series.set(phase, points);
  }

  for (const points of series.values()) {
    if (points.length < 5) continue;
    const sorted = points.map((p) => p.value).sort((a, b) => a - b);
    const lower = quantile(sorted, 0.25),
      upper = quantile(sorted, 0.75);
    const fence = 1.5 * (upper - lower);
    for (const p of points) p.outlier = p.value < lower - fence || p.value > upper + fence;
  }
  return Array.from(series.values()).flat();
}
