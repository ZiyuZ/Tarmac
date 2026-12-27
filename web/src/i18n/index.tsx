import { createContext, useCallback, useContext, useLayoutEffect, type ReactNode } from 'react';
import { createPreference } from '../hooks/preference';
import { en, type TranslationKeys } from './en';
import { zh } from './zh';

export type Lang = 'en' | 'zh-CN';
export type LangPref = 'auto' | Lang;

const useLangPreference = createPreference<LangPref>('tarmac-lang', 'auto', raw =>
  raw === 'en' || raw === 'zh-CN' ? raw : 'auto',
);

function resolveLang(pref: LangPref): Lang {
  if (pref !== 'auto') return pref;
  return navigator.language.toLowerCase().startsWith('zh') ? 'zh-CN' : 'en';
}

interface I18nContextValue {
  lang: Lang;
  langPref: LangPref;
  setLangPref: (pref: LangPref) => void;
  toggleLang: () => void;
  t: TranslationKeys;
}

const I18nContext = createContext<I18nContextValue | null>(null);

export function I18nProvider({ children }: { children: ReactNode }) {
  const [langPref, setLangPref] = useLangPreference();
  const lang = resolveLang(langPref);

  useLayoutEffect(() => {
    document.documentElement.lang = lang;
  }, [lang]);

  const toggleLang = useCallback(() => {
    setLangPref(lang === 'en' ? 'zh-CN' : 'en');
  }, [lang, setLangPref]);

  const t = lang === 'zh-CN' ? zh : en;

  return (
    <I18nContext.Provider value={{ lang, langPref, setLangPref, toggleLang, t }}>
      {children}
    </I18nContext.Provider>
  );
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
