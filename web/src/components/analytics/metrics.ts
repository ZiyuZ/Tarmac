import type { JobMetric } from '../../types';

// Use the same convention in per-job tables and batch comparisons.
export function isMinimizeMetric(key: string): boolean {
  return /loss|error|(?:^|[^a-z])(?:err|[nr]?mse|mae|mape|perplexity|ppl|wer|cer|fpr|fnr|latency|duration|elapsed|time)(?:$|[^a-z])/i.test(
    key,
  );
}

// Some reporters send the epoch twice (step and metrics.epoch). When they
// differ, retain both values and label the independent counter as Step.
export function metricLayout(rows: JobMetric[], stepLabel: string, sampleLabel: string) {
  const keys = new Set<string>();
  for (const row of rows) {
    for (const key of Object.keys(row.metrics)) keys.add(key);
  }
  const epoch = [...keys].find((k) => k.toLowerCase() === 'epoch');
  const useEpoch =
    epoch &&
    rows.every(
      (r) =>
        Number.isFinite(r.metrics[epoch]) && (r.step === undefined || r.step === r.metrics[epoch]),
    );
  if (useEpoch) keys.delete(epoch);
  const useStep = rows.every((row) => row.step !== undefined);
  const axis = useEpoch ? 'Epoch' : !useStep ? sampleLabel : epoch ? 'Step' : stepLabel;
  // Pick one coordinate system, including for mixed numbered/unnumbered logs.
  const samples = rows.map((r, i) => ({
    ...r,
    step: useEpoch ? r.metrics[epoch] : useStep ? r.step! : i + 1,
  }));
  const columns = [...keys].sort();
  const groups = new Map<string, string[]>();
  for (const key of columns) {
    const prefix = key.indexOf('/');
    const name = prefix > 0 ? key.slice(0, prefix) : '';
    const members = groups.get(name) ?? [];
    members.push(key);
    groups.set(name, members);
  }
  return { columns, groups, axis, samples };
}

// Split a crowded chart, or one where a series would occupy less than a
// tenth of the shared vertical range. Keep similar curves on a common scale.
export function preferSplit(series: { points: { value: number }[] }[]) {
  if (series.length < 2) return false;
  if (series.length > 5) return true;
  let low = Infinity,
    high = -Infinity,
    smallest = Infinity;
  for (const { points } of series) {
    let min = Infinity,
      max = -Infinity;
    for (const { value } of points) {
      min = Math.min(min, value);
      max = Math.max(max, value);
    }
    low = Math.min(low, min);
    high = Math.max(high, max);
    if (max > min) smallest = Math.min(smallest, max - min);
  }
  return smallest < (high - low) / 10;
}
