import { createContext, useCallback, useContext, useLayoutEffect, useState, type ReactNode } from 'react';
import { en, type TranslationKeys } from './en';
import { zh } from './zh';

export type Lang = 'en' | 'zh-CN';
export type LangPref = 'auto' | Lang;

const STORAGE_KEY = 'tarmac-lang';

function loadLangPref(): LangPref {
  try {
    const saved = localStorage.getItem(STORAGE_KEY);
    if (saved === 'en' || saved === 'zh-CN' || saved === 'auto') return saved;
  } catch {
    /* ignore */
  }
  return 'auto';
}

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
  const [langPref, setLangPrefState] = useState<LangPref>(loadLangPref);
  const lang = resolveLang(langPref);

  const setLangPref = useCallback((pref: LangPref) => {
    setLangPrefState(pref);
    try {
      if (pref === 'auto') localStorage.removeItem(STORAGE_KEY);
      else localStorage.setItem(STORAGE_KEY, pref);
    } catch {
      /* ignore */
    }
  }, []);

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
