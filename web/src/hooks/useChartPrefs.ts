import { useCallback, useMemo, useSyncExternalStore } from 'react';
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

type LocalViewKey =
  | 'metricsView'
  | 'metricsTransposed'
  | 'comparisonTransposed'
  | 'layout'
  | 'sort';

type LocalViewPrefs = Pick<ChartPrefs, LocalViewKey>;

const STORAGE_KEY = 'tarmac-view-prefs';

const defaultLocal: LocalViewPrefs = {
  metricsView: 'chart',
  metricsTransposed: false,
  comparisonTransposed: false,
  layout: 'auto',
  sort: { key: '', ascending: true },
};

const defaultSynced: Pick<ChartPrefs, 'metricDecimals' | 'emaEnabled' | 'emaAlpha'> = {
  metricDecimals: 4,
  emaEnabled: false,
  emaAlpha: 0.6,
};

function loadLocal(): Partial<LocalViewPrefs> {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return {};
    const parsed = JSON.parse(raw);
    return parsed && typeof parsed === 'object' ? (parsed as Partial<LocalViewPrefs>) : {};
  } catch {
    return {};
  }
}

let localState: Partial<LocalViewPrefs> = loadLocal();
const listeners = new Set<() => void>();

function subscribeLocal(cb: () => void) {
  listeners.add(cb);
  return () => {
    listeners.delete(cb);
  };
}

function patchLocal(patch: Partial<LocalViewPrefs>) {
  localState = { ...localState, ...patch };
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(localState));
  } catch {
    /* Storage is optional. */
  }
  listeners.forEach((cb) => cb());
}

const LOCAL_KEYS = new Set<string>([
  'metricsView',
  'metricsTransposed',
  'comparisonTransposed',
  'layout',
  'sort',
]);

export function useChartPrefs() {
  const { settings, updateUI, canEdit: canEditServer } = useSystemSettings();
  const local = useSyncExternalStore(subscribeLocal, () => localState);

  const prefs: ChartPrefs = useMemo(
    () => ({
      metricsView: local.metricsView ?? settings?.ui.metricsView ?? defaultLocal.metricsView,
      metricsTransposed:
        local.metricsTransposed ?? settings?.ui.metricsTransposed ?? defaultLocal.metricsTransposed,
      comparisonTransposed:
        local.comparisonTransposed ??
        settings?.ui.comparisonTransposed ??
        defaultLocal.comparisonTransposed,
      layout: local.layout ?? settings?.ui.layout ?? defaultLocal.layout,
      sort: local.sort ?? settings?.ui.sort ?? defaultLocal.sort,
      metricDecimals: settings?.ui.metricDecimals ?? defaultSynced.metricDecimals,
      emaEnabled: settings?.ui.emaEnabled ?? defaultSynced.emaEnabled,
      emaAlpha: settings?.ui.emaAlpha ?? defaultSynced.emaAlpha,
    }),
    [local, settings?.ui],
  );

  const updatePrefs = useCallback(
    (patch: Partial<ChartPrefs>) => {
      const localPatch: Partial<LocalViewPrefs> = {};
      const serverPatch: Partial<UISettings> = {};
      for (const [k, v] of Object.entries(patch)) {
        if (LOCAL_KEYS.has(k)) {
          (localPatch as Record<string, unknown>)[k] = v;
        } else {
          (serverPatch as Record<string, unknown>)[k] = v;
        }
      }
      if (Object.keys(localPatch).length > 0) {
        patchLocal(localPatch);
      }
      if (Object.keys(serverPatch).length > 0) {
        updateUI(serverPatch, 'charts');
      }
    },
    [updateUI],
  );

  // Viewing layout toggles are always editable locally; server-synced chart settings use canEditServer.
  return { prefs, updatePrefs, canEdit: true, canEditServer };
}
