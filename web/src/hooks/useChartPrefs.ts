import { useCallback, useEffect, useState } from 'react';

export interface ChartPrefs {
  metricsView: 'chart' | 'table';
  layout: 'auto' | 'overlay' | 'split';
  metricDecimals: number;
  stepLabel: 'Epoch' | 'Step';
  emaEnabled: boolean;
  emaAlpha: number;
}

const STORAGE_KEY = 'tarmac-chart-prefs';
const SYNC_EVENT = 'tarmac-chart-prefs-change';

const DEFAULT_PREFS: ChartPrefs = {
  metricsView: 'chart',
  layout: 'auto',
  metricDecimals: 4,
  stepLabel: 'Epoch',
  emaEnabled: false,
  emaAlpha: 0.6,
};

function decimals(value?: number): number {
  return value !== undefined && Number.isInteger(value) && value >= 1 && value <= 6
    ? value
    : DEFAULT_PREFS.metricDecimals;
}

function clampAlpha(val: number): number {
  if (!Number.isFinite(val)) return DEFAULT_PREFS.emaAlpha;
  return Math.min(0.95, Math.max(0.1, Math.round(val * 100) / 100));
}

// Keep the preference across job switches even if the browser blocks storage.
let memoryPrefs: ChartPrefs | undefined;

function readPrefs(): ChartPrefs {
  if (memoryPrefs) return memoryPrefs;
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return DEFAULT_PREFS;
    const parsed = JSON.parse(raw) as Partial<ChartPrefs>;
    return {
      layout: parsed.layout === 'overlay' || parsed.layout === 'split' ? parsed.layout : 'auto',
      metricDecimals: decimals(parsed.metricDecimals),
      stepLabel: parsed.stepLabel === 'Step' ? 'Step' : 'Epoch',
      metricsView: parsed.metricsView === 'table' ? 'table' : 'chart',
      emaEnabled:
        typeof parsed.emaEnabled === 'boolean' ? parsed.emaEnabled : DEFAULT_PREFS.emaEnabled,
      emaAlpha:
        typeof parsed.emaAlpha === 'number' ? clampAlpha(parsed.emaAlpha) : DEFAULT_PREFS.emaAlpha,
    };
  } catch {
    return DEFAULT_PREFS;
  }
}

function writePrefs(prefs: ChartPrefs): void {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(prefs));
    memoryPrefs = undefined;
  } catch {
    memoryPrefs = prefs;
  }
  window.dispatchEvent(new CustomEvent<ChartPrefs>(SYNC_EVENT, { detail: prefs }));
}

export function useChartPrefs() {
  const [prefs, setPrefs] = useState<ChartPrefs>(readPrefs);

  useEffect(() => {
    const handleSync = (e: Event) => {
      const detail = (e as CustomEvent<ChartPrefs>).detail;
      if (detail) {
        setPrefs(detail);
      } else {
        setPrefs(readPrefs());
      }
    };
    const handleStorage = (e: StorageEvent) => {
      if (e.key === STORAGE_KEY || e.key === null) {
        memoryPrefs = undefined;
        setPrefs(readPrefs());
      }
    };
    window.addEventListener(SYNC_EVENT, handleSync);
    window.addEventListener('storage', handleStorage);
    return () => {
      window.removeEventListener(SYNC_EVENT, handleSync);
      window.removeEventListener('storage', handleStorage);
    };
  }, []);

  const updatePrefs = useCallback((patch: Partial<ChartPrefs>) => {
    const prev = readPrefs();
    writePrefs({
      layout: patch.layout ?? prev.layout,
      metricDecimals: decimals(patch.metricDecimals ?? prev.metricDecimals),
      stepLabel: patch.stepLabel ?? prev.stepLabel,
      metricsView: patch.metricsView ?? prev.metricsView,
      emaEnabled: patch.emaEnabled ?? prev.emaEnabled,
      emaAlpha: patch.emaAlpha !== undefined ? clampAlpha(patch.emaAlpha) : prev.emaAlpha,
    });
  }, []);

  const setEmaEnabled = useCallback(
    (emaEnabled: boolean) => updatePrefs({ emaEnabled }),
    [updatePrefs],
  );

  const setEmaAlpha = useCallback(
    (emaAlpha: number) => updatePrefs({ emaAlpha }),
    [updatePrefs],
  );

  return { prefs, setEmaEnabled, setEmaAlpha, updatePrefs };
}
