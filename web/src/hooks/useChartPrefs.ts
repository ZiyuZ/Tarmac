import { useCallback } from 'react';
import { createPreference } from './preference';

export interface ChartPrefs {
  metricsView: 'chart' | 'table';
  layout: 'auto' | 'overlay' | 'split';
  metricDecimals: number;
  emaEnabled: boolean;
  emaAlpha: number;
  sort: { key: string; ascending: boolean };
}

const defaults: ChartPrefs = {
  metricsView: 'chart',
  layout: 'auto',
  metricDecimals: 4,
  emaEnabled: false,
  emaAlpha: 0.6,
  sort: { key: '', ascending: true },
};

const usePreferences = createPreference<ChartPrefs>('tarmac-chart-prefs', defaults, raw => {
  const data = JSON.parse(raw);
  return {
    metricsView: data.metricsView === 'table' ? 'table' : 'chart',
    layout: ['split', 'overlay'].includes(data.layout) ? data.layout : 'auto',
    metricDecimals: Number.isInteger(data.metricDecimals) && data.metricDecimals >= 1 && data.metricDecimals <= 6
      ? data.metricDecimals : defaults.metricDecimals,
    emaEnabled: data.emaEnabled === true,
    emaAlpha: Number.isFinite(data.emaAlpha) && data.emaAlpha >= 0.1 && data.emaAlpha <= 0.95
      ? data.emaAlpha : defaults.emaAlpha,
    sort: typeof data.sort?.key === 'string' && typeof data.sort.ascending === 'boolean'
      ? data.sort : defaults.sort,
  };
});

export function useChartPrefs() {
  const [prefs, setPrefs] = usePreferences();
  const updatePrefs = useCallback((patch: Partial<ChartPrefs>) => setPrefs(current => ({ ...current, ...patch })), [setPrefs]);
  return { prefs, updatePrefs };
}
