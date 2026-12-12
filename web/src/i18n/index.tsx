import { useSystemSettings } from '../hooks/useSystemSettings';
import { createContext, useContext, useLayoutEffect, type ReactNode } from 'react';
import { en, type TranslationKeys } from './en';
import { zh } from './zh';

export type Lang = 'en' | 'zh-CN';

const STORAGE_KEY = 'tarmac-lang';

interface I18nContextValue {
  lang: Lang;
  toggleLang: () => void;
  t: TranslationKeys;
}

const I18nContext = createContext<I18nContextValue | null>(null);

export function I18nProvider({ children }: { children: ReactNode }) {
  const { settings, updateUI } = useSystemSettings();
  const chosen = settings?.ui.lang;
  const lang: Lang =
    chosen === 'auto'
      ? navigator.language.toLowerCase().startsWith('zh')
        ? 'zh-CN'
        : 'en'
      : (chosen ?? (document.documentElement.lang === 'zh-CN' ? 'zh-CN' : 'en'));
  const setLang = (lang: Lang) => updateUI({ lang }, 'appearance');

  useLayoutEffect(() => {
    try {
      localStorage.setItem(STORAGE_KEY, lang);
    } catch {
      // ignore
    }
    document.documentElement.lang = lang;
  }, [lang]);

  const toggleLang = () => setLang(lang === 'en' ? 'zh-CN' : 'en');
  const t = lang === 'zh-CN' ? zh : en;

  return <I18nContext.Provider value={{ lang, toggleLang, t }}>{children}</I18nContext.Provider>;
}

export function useI18n(): I18nContextValue {
  const ctx = useContext(I18nContext);
  if (!ctx) {
    throw new Error('useI18n must be used within I18nProvider');
  }
  return ctx;
}

export function interpolate(template: string, vars: Record<string, string | number>): string {
  return template.replace(/\{(\w+)\}/g, (_, key) => (key in vars ? String(vars[key]) : `{${key}}`));
}
