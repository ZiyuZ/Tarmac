import { useCallback, useEffect, useState } from 'react';

export interface ChartPrefs {
  emaEnabled: boolean;
  emaAlpha: number;
}

const STORAGE_KEY = 'tarmac-chart-prefs';
const SYNC_EVENT = 'tarmac-chart-prefs-change';

const DEFAULT_PREFS: ChartPrefs = {
  emaEnabled: false,
  emaAlpha: 0.6,
};

function clampAlpha(val: number): number {
  if (!Number.isFinite(val)) return DEFAULT_PREFS.emaAlpha;
  return Math.min(0.95, Math.max(0.1, Math.round(val * 100) / 100));
}

function readPrefs(): ChartPrefs {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return DEFAULT_PREFS;
    const parsed = JSON.parse(raw) as Partial<ChartPrefs>;
    return {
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
  } catch {
    // ignore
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
      if (e.key === STORAGE_KEY) {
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
    setPrefs((prev) => {
      const next: ChartPrefs = {
        emaEnabled: patch.emaEnabled ?? prev.emaEnabled,
        emaAlpha: patch.emaAlpha !== undefined ? clampAlpha(patch.emaAlpha) : prev.emaAlpha,
      };
      writePrefs(next);
      return next;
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
