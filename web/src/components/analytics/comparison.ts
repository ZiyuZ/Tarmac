import type { BatchMetricsSummary, BatchMetricsSummaryRow, MetricSample } from '../../types';
import { formatEpoch } from '../../utils.ts';
import { finalPhase, metricColumns, type MetricColumn } from './metrics.ts';

export interface ComparisonColumn extends MetricColumn {
  sample: (row: BatchMetricsSummaryRow) => MetricSample | undefined;
  best?: number;
}

export function comparisonColumns(summary: BatchMetricsSummary, mode: 'latest' | 'test') {
  const final = mode === 'test';
  const entries = summary.rows.flatMap((row) =>
    Object.entries(row.phase_metrics).flatMap(([phase, values]) =>
      finalPhase(phase) === final ? Object.keys(values).map((key) => ({ phase, key })) : [],
    ),
  );
  return metricColumns(entries).map((column): ComparisonColumn => {
    const { phase, key, goal } = column;
    const sample = (row: BatchMetricsSummaryRow) => row.phase_metrics[phase]?.[key];
    let best: number | undefined;
    if (goal) {
      for (const row of summary.rows) {
        if (row.status !== 'succeeded') continue;
        const value = sample(row)?.value;
        if (value === undefined || !Number.isFinite(value)) continue;
        if (best === undefined || (goal === 'min' ? value < best : value > best)) best = value;
      }
    }
    return { ...column, sample, best };
  });
}

export function sampleTitle(sample: MetricSample) {
  return [
    sample.epoch !== undefined && 'Epoch ' + formatEpoch(sample.epoch),
    sample.step !== undefined && sample.step !== sample.epoch && 'Step ' + sample.step,
    String(sample.value),
  ]
    .filter(Boolean)
    .join(' · ');
}

export interface ConfigColumn {
  name: string;
  label?: 'elapsed' | 'conclusion';
  value: (row: BatchMetricsSummaryRow) => number | string | undefined;
}

// Preserve the distinction between missing, null and string values. Sort
// nested object keys to avoid showing differences caused by insertion order.
function configValue(row: BatchMetricsSummaryRow, key: string) {
  if (!row.config || !Object.hasOwn(row.config, key)) return undefined;
  return JSON.stringify(row.config[key], (_, value) =>
    value && typeof value === 'object' && !Array.isArray(value)
      ? Object.fromEntries(
          Object.keys(value)
            .sort()
            .map((k) => [k, value[k]]),
        )
      : value,
  );
}

export function configColumns(rows: BatchMetricsSummaryRow[]) {
  const columns: ConfigColumn[] = [];
  if (rows.some((row) => row.duration_sec !== undefined)) {
    columns.push({ name: 'duration_sec', label: 'elapsed', value: (row) => row.duration_sec });
  }
  if (rows.some((row) => row.conclusion)) {
    columns.push({ name: 'conclusion', label: 'conclusion', value: (row) => row.conclusion });
  }
  const keys = new Set(rows.flatMap((row) => Object.keys(row.config ?? {})));
  const common: ConfigColumn[] = [];
  for (const key of [...keys].sort()) {
    const value = (row: BatchMetricsSummaryRow) => configValue(row, key);
    const values = new Set(rows.map(value));
    (values.size > 1 ? columns : common).push({ name: 'config.' + key, value });
  }
  return columns.concat(common);
}

export function comparisonCsv(
  rows: BatchMetricsSummaryRow[],
  fields: (ComparisonColumn | ConfigColumn)[],
  transposed: boolean,
) {
  const data = [
    ['job_id', 'job_name', 'status', 'node', ...fields.map((field) => field.name)],
    ...rows.map((row) => [
      row.job_id,
      row.job_name,
      row.status,
      row.node,
      ...fields.map((field) => ('value' in field ? field.value(row) : field.sample(row)?.value)),
    ]),
  ];
  return transposed ? data[0].map((_, i) => data.map((row) => row[i])) : data;
}
