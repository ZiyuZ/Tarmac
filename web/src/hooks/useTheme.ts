import { useCallback, useLayoutEffect, useSyncExternalStore } from 'react';
import { useSystemSettings } from './useSystemSettings';
import { palettes, type UISettings } from '../types';

export type Theme = UISettings['theme'];

const STORAGE_KEY = 'tarmac-theme';
const listeners = new Set<() => void>();

function readLocalTheme(): Theme | null {
  try {
    const saved = localStorage.getItem(STORAGE_KEY);
    return saved === 'dark' || saved === 'light' ? saved : null;
  } catch {
    return null;
  }
}

let localTheme: Theme | null = readLocalTheme();

function subscribeTheme(cb: () => void) {
  listeners.add(cb);
  return () => {
    listeners.delete(cb);
  };
}

function setLocalTheme(value: Theme) {
  localTheme = value;
  try {
    localStorage.setItem(STORAGE_KEY, value);
  } catch {
    /* Storage is optional. */
  }
  listeners.forEach((cb) => cb());
}

export function useTheme() {
  const { settings, canEdit, updateUI } = useSystemSettings();
  const stored = useSyncExternalStore(subscribeTheme, () => localTheme);
  const theme: Theme =
    stored ??
    settings?.ui.theme ??
    (document.documentElement.classList.contains('dark') ? 'dark' : 'light');
  const paletteKey = settings?.ui.palette ?? 'default';
  const palette = palettes[paletteKey][theme];

  useLayoutEffect(() => {
    document.documentElement.dataset.palette = palette;
    document.documentElement.classList.toggle('dark', theme === 'dark');
    try {
      localStorage.setItem(STORAGE_KEY, theme);
      localStorage.setItem('tarmac-palette', palette);
    } catch {
      /* Storage is optional. */
    }
  }, [theme, palette]);

  const setTheme = useCallback(
    (value: Theme) => {
      setLocalTheme(value);
      if (canEdit) {
        updateUI({ theme: value }, 'appearance');
      }
    },
    [canEdit, updateUI],
  );

  return {
    theme,
    setTheme,
    toggle: () => setTheme(theme === 'light' ? 'dark' : 'light'),
  };
}
