import { useLayoutEffect } from 'react';
import { useSystemSettings } from './useSystemSettings';
import type { UISettings } from '../types';

export type Theme = UISettings['theme'];

export function useTheme() {
  const { settings, updateUI } = useSystemSettings();
  const theme =
    settings?.ui.theme ?? (document.documentElement.classList.contains('dark') ? 'dark' : 'light');
  const palette = settings?.ui[theme === 'dark' ? 'darkPalette' : 'lightPalette'];
  useLayoutEffect(() => {
    if (!palette) return;
    document.documentElement.dataset.palette = palette;
    document.documentElement.classList.toggle('dark', theme === 'dark');
    // Cache only the launch colors for the next first paint.
    try {
      localStorage.setItem('tarmac-theme', theme);
      localStorage.setItem('tarmac-palette', palette);
    } catch {
      /* Storage is optional. */
    }
  }, [theme, palette]);
  const setTheme = (value: Theme) => updateUI({ theme: value }, 'appearance');
  return { theme, setTheme, toggle: () => setTheme(theme === 'light' ? 'dark' : 'light') };
}
