import { useLayoutEffect } from 'react';
import { createPreference } from './preference';

export type Theme = 'light' | 'dark';
const useThemePreference = createPreference<Theme>('tarmac-theme', 'light', raw =>
  raw === 'dark' ? 'dark' : 'light',
);

export function useTheme() {
  const [theme, setTheme] = useThemePreference();
  useLayoutEffect(() => {
    document.documentElement.classList.toggle('dark', theme === 'dark');
  }, [theme]);
  return { theme, setTheme, toggle: () => setTheme(theme === 'light' ? 'dark' : 'light') };
}
