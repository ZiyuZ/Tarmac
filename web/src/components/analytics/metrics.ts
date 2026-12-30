import goals from '../../../../internal/results/goals.json' with { type: 'json' };
import type { JobMetric } from '../../types';
import { formatEpoch } from '../../utils.ts';

export function finalPhase(phase: string): phase is 'test' | 'summary' {
  return phase === 'test' || phase === 'summary';
}

export type Goal = 'min' | 'max';

export function isCoordinate(key: string) {
  return key === 'epoch';
}

// The CLI and dashboard use the same direction rules for named measurements.
const minimize = new RegExp(goals.min, 'i');
const maximize = new RegExp(goals.max, 'i');

export function metricGoal(key: string): Goal | null {
  if (minimize.test(key)) return 'min';
  if (maximize.test(key)) return 'max';
  return null;
}

// A coordinate can be shared across series only when it increases within each
// run and phase. A local step that resets cannot be used as a sort key.
interface Coordinates {
  epoch?: number;
  step?: number;
  phase?: string;
  jobId?: string;
}

export function curveAxis(points: Coordinates[]) {
  function increasing(axis: 'epoch' | 'step') {
    const previous = new Map<string, number>();
    return points.every((p) => {
      const key = JSON.stringify([p.jobId, p.phase]);
      const x = p[axis];
      if (x === undefined || !Number.isFinite(x) || x <= (previous.get(key) ?? -Infinity))
        return false;
      previous.set(key, x);
      return true;
    });
  }
  return increasing('epoch') ? 'epoch' : increasing('step') ? 'step' : 'sample';
}

export function coordinateAxis(field: ReturnType<typeof curveAxis>, sampleLabel: string) {
  return {
    axis: field === 'epoch' ? 'Epoch' : field === 'step' ? 'Step' : sampleLabel,
    formatX: field === 'epoch' ? formatEpoch : String,
  };
}

export function coordinateDetail(
  field: ReturnType<typeof curveAxis>,
  epoch?: number,
  step?: number,
) {
  return [
    field !== 'epoch' && epoch != null ? 'Epoch ' + formatEpoch(epoch) : '',
    field !== 'step' && step != null && (field !== 'epoch' || step !== epoch) ? 'Step ' + step : '',
  ]
    .filter(Boolean)
    .join(' · ');
}

export function metricLayout(rows: JobMetric[], sampleLabel: string) {
  const field = curveAxis(
    rows.map((row) => ({ phase: row.phase, epoch: row.metrics.epoch, step: row.step })),
  );
  const samples = rows.map((row, i) => ({
    ...row,
    x: field === 'epoch' ? row.metrics.epoch : field === 'step' ? row.step! : i + 1,
  }));
  return { ...coordinateAxis(field, sampleLabel), field, samples } as const;
}

export interface MetricColumn {
  phase: string;
  id: string;
  name: string;
  group: string;
  key: string;
  goal: Goal | null;
}

export interface Observation {
  x: number;
  detail: string;
  values: Map<string, number>;
}

export function metricMatcher(query: string) {
  const terms = query.toLowerCase().match(/[\p{L}\p{N}]+/gu);
  if (!terms) return null;
  return ({ phase, key }: { phase: string; key: string }) => {
    const name = (phase + key).toLowerCase().replace(/[^\p{L}\p{N}]/gu, '');
    return terms.every((term) => name.includes(term));
  };
}

export function metricColumns(entries: { phase: string; key: string }[]): MetricColumn[] {
  const columns = new Map<string, MetricColumn>();
  const phases = new Set(entries.map(({ phase }) => phase));
  for (const { phase, key } of entries) {
    if (isCoordinate(key)) continue;
    const id = JSON.stringify([phase, key]);
    const prefix = key.includes('/') ? key.split('/')[0] : '';
    const showPhase = (phases.size > 1 || phase !== 'train') && !prefix;
    const name = showPhase ? phase + '/' + key : key;
    columns.set(id, {
      id,
      phase,
      key,
      name,
      group: prefix || (showPhase ? phase : ''),
      goal: metricGoal(key),
    });
  }
  const seen = new Set<string>();
  const duplicate = new Set<string>();
  for (const { name } of columns.values()) {
    if (seen.has(name)) duplicate.add(name);
    seen.add(name);
  }
  for (const column of columns.values()) {
    if (duplicate.has(column.name)) column.name = column.phase + ' · ' + column.key;
  }
  return [...columns.values()].sort((a, b) => a.name.localeCompare(b.name));
}

// Only align values with an actual common coordinate. Different phases with
// the same key always get separate columns, regardless of reporting order.
export function trainingView(rows: JobMetric[], sampleLabel: string) {
  const { axis, formatX, field, samples } = metricLayout(rows, sampleLabel);
  const entries = new Map<string, { phase: string; key: string }>();
  const aligned = new Map<number, Observation>();
  for (const row of samples) {
    const phase = row.phase;
    const detail = coordinateDetail(field, row.metrics.epoch, row.step);
    const observation = aligned.get(row.x) ?? {
      x: row.x,
      detail,
      values: new Map<string, number>(),
    };
    if (detail !== observation.detail) observation.detail = '';
    for (const [key, value] of Object.entries(row.metrics)) {
      if (isCoordinate(key) || !Number.isFinite(value)) continue;
      const id = JSON.stringify([phase, key]);
      if (!entries.has(id)) entries.set(id, { phase, key });
      observation.values.set(id, value);
    }
    if (observation.values.size) aligned.set(row.x, observation);
  }
  return {
    axis,
    formatX,
    columns: metricColumns([...entries.values()]),
    observations: [...aligned.values()].sort((a, b) => a.x - b.x),
  };
}

export function bestObservation(rows: Observation[], id: string, goal: Goal | null) {
  if (!goal) return;
  let best: Observation | undefined;
  for (const row of rows) {
    const value = row.values.get(id);
    if (value === undefined) continue;
    if (!best || (goal === 'min' ? value < best.values.get(id)! : value > best.values.get(id)!))
      best = row;
  }
  return best;
}

export function metricGroups(columns: MetricColumn[]) {
  const groups = new Map<string, MetricColumn[]>();
  function add(key: string, column: MetricColumn) {
    const members = groups.get(key) ?? [];
    members.push(column);
    groups.set(key, members);
  }
  const families = new Map<string, MetricColumn[]>();
  for (const column of columns) {
    add(column.group, column);
    const family = column.key.split('/').at(-1)!.split('@')[0];
    if (family) families.set(family, [...(families.get(family) ?? []), column]);
  }
  if (groups.size <= 1) groups.clear();
  for (const [family, members] of families) {
    if (members.length > 1 && members.length < columns.length && !groups.has(family))
      groups.set(family, members);
  }
  return groups;
}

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
