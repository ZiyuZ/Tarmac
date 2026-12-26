import { useCallback, useSyncExternalStore } from 'react';

export interface ChartPrefs {
  metricsView: 'chart' | 'table';
  layout: 'auto' | 'overlay' | 'split';
  metricDecimals: number;
  emaEnabled: boolean;
  emaAlpha: number;
  sort: { key: string; ascending: boolean };
}

const STORAGE_KEY = 'tarmac-chart-prefs';

const defaults: ChartPrefs = {
  metricsView: 'chart',
  layout: 'auto',
  metricDecimals: 4,
  emaEnabled: false,
  emaAlpha: 0.6,
  sort: { key: '', ascending: true },
};

function load(): ChartPrefs {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return defaults;
    const parsed = JSON.parse(raw);
    if (parsed && typeof parsed === 'object') {
      return { ...defaults, ...parsed };
    }
  } catch {
    /* ignore */
  }
  return defaults;
}

let state: ChartPrefs = load();
const listeners = new Set<() => void>();

function subscribe(cb: () => void) {
  listeners.add(cb);
  return () => {
    listeners.delete(cb);
  };
}

function write(patch: Partial<ChartPrefs>) {
  state = { ...state, ...patch };
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(state));
  } catch {
    /* ignore */
  }
  listeners.forEach((cb) => cb());
}

export function useChartPrefs() {
  const prefs = useSyncExternalStore(subscribe, () => state);
  const updatePrefs = useCallback((patch: Partial<ChartPrefs>) => write(patch), []);
  return { prefs, updatePrefs, canEdit: true };
}
