import { useLayoutEffect } from 'react';
import { useSystemSettings } from './useSystemSettings';

export type Theme = 'light' | 'dark';

export function useTheme() {
  const { settings, updateUI } = useSystemSettings();
  const theme =
    settings?.ui.theme ?? (document.documentElement.classList.contains('dark') ? 'dark' : 'light');
  useLayoutEffect(() => {
    document.documentElement.classList.toggle('dark', theme === 'dark');
    // Cache only the launch colors for the next first paint.
    try {
      localStorage.setItem('tarmac-theme', theme);
    } catch {
      /* Storage is optional. */
    }
  }, [theme]);
  const setTheme = (value: Theme) => updateUI({ theme: value }, 'appearance');
  return { theme, setTheme, toggle: () => setTheme(theme === 'light' ? 'dark' : 'light') };
}
