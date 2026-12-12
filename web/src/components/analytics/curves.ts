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

// Reports may split a single step into multiple metric payloads. Keep phases
// independent, merge by key in report order, and preserve unnumbered samples.
export function mergeMetricSteps(entries: JobMetric[]): JobMetric[] {
  const rows: JobMetric[] = [];
  const positions = new Map<string, number>();
  for (const entry of entries) {
    if (entry.step === undefined) {
      rows.push(entry);
      continue;
    }
    const key = JSON.stringify([entry.phase || 'train', entry.step, entry.metrics?.epoch]);
    const index = positions.get(key);
    if (index === undefined) {
      positions.set(key, rows.length);
      rows.push(entry);
    } else {
      rows[index] = { ...entry, metrics: { ...rows[index].metrics, ...entry.metrics } };
    }
  }
  return rows;
}

// Look for unusual observations within each job and phase independently.
// The summary and final results have no place on a training trajectory.
export function curvePoints(jobId: string, name: string, entries: JobMetric[], metric: string) {
  const series = new Map<string, Point[]>();
  for (const entry of mergeMetricSteps(entries)) {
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
