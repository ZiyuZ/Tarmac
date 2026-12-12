import type { UISettings } from '../types';
import { useSystemSettings } from './useSystemSettings';

export type ChartPrefs = Pick<
  UISettings,
  | 'metricsView'
  | 'metricsTransposed'
  | 'comparisonTransposed'
  | 'layout'
  | 'metricDecimals'
  | 'emaEnabled'
  | 'emaAlpha'
  | 'sort'
>;

// First render only. Controls remain read-only until the controller responds.
const initial: ChartPrefs = {
  metricsView: 'chart',
  metricsTransposed: false,
  comparisonTransposed: false,
  layout: 'auto',
  metricDecimals: 4,
  emaEnabled: false,
  emaAlpha: 0.6,
  sort: { key: '', ascending: true },
};

export function useChartPrefs() {
  const { settings, updateUI, canEdit } = useSystemSettings();
  return { prefs: settings?.ui ?? initial, updatePrefs: updateUI, canEdit };
}
