import React, { createContext, useCallback, useContext, useEffect, useMemo, useState } from 'react';
import { apiJSON } from '../api/client';
import { en, type TranslationKey } from './en';
import { es } from './es';

export type LocaleCode = 'en' | 'es';

export const LOCALE_LABELS: Record<LocaleCode, string> = {
  en: 'English',
  es: 'Español',
};

const CATALOGS: Record<LocaleCode, Record<TranslationKey, string>> = {
  en,
  es,
};

export function translateForLocale(
  locale: LocaleCode,
  key: TranslationKey,
  vars?: Record<string, string | number>,
): string {
  const cat = CATALOGS[locale] ?? CATALOGS.en;
  const raw = cat[key] ?? CATALOGS.en[key] ?? key;
  if (!vars) return raw;
  return raw.replace(/\{(\w+)\}/g, (_, k: string) =>
    vars[k] !== undefined && vars[k] !== null ? String(vars[k]) : `{${k}}`,
  );
}

interface UIPrefsResponse {
  locale: string;
  default_locale: string;
  enabled: string[];
  source?: string;
}

const STORAGE_KEY = 'rmm_locale';

function normalizeLocale(raw?: string | null): LocaleCode | null {
  if (!raw) return null;
  const norm = raw.trim().toLowerCase().replace('_', '-');
  if (norm === 'es' || norm.startsWith('es-')) return 'es';
  if (norm === 'en' || norm.startsWith('en-')) return 'en';
  return null;
}

function readQueryLocale(): LocaleCode | null {
  try {
    const params = new URLSearchParams(window.location.search);
    return normalizeLocale(params.get('locale'));
  } catch {
    return null;
  }
}

function detectInitialLocale(): LocaleCode {
  const fromQuery = readQueryLocale();
  if (fromQuery) return fromQuery;
  try {
    const stored = normalizeLocale(localStorage.getItem(STORAGE_KEY));
    if (stored) return stored;
  } catch {
    // ignore storage access errors
  }
  const fromNav = normalizeLocale(typeof navigator !== 'undefined' ? navigator.language : null);
  return fromNav ?? 'en';
}

interface I18nContextValue {
  locale: LocaleCode;
  enabledLocales: LocaleCode[];
  setLocale: (next: LocaleCode) => Promise<void>;
  t: (key: TranslationKey, vars?: Record<string, string | number>) => string;
  tStatus: (status: string) => string;
  formatDate: (iso?: string | null) => string;
  formatNumber: (n: number) => string;
}

const I18nContext = createContext<I18nContextValue | null>(null);

export function I18nProvider({ children }: { children: React.ReactNode }) {
  const [locale, setLocaleState] = useState<LocaleCode>(detectInitialLocale);
  const [enabledLocales, setEnabledLocales] = useState<LocaleCode[]>(['en', 'es']);

  // Keep <html lang="..."> synced for accessibility and browser tooling
  useEffect(() => {
    document.documentElement.lang = locale;
  }, [locale]);

  // Hydrate server-resolved locale preference (user DB pref -> cookie -> Accept-Language -> default)
  useEffect(() => {
    const queryLocale = readQueryLocale();
    const qs = queryLocale ? `?locale=${encodeURIComponent(queryLocale)}` : '';
    void apiJSON<UIPrefsResponse>(`/api/v1/ui/prefs${qs}`)
      .then((prefs) => {
        const enabled = (prefs.enabled || ['en', 'es'])
          .map((c) => normalizeLocale(c))
          .filter((c): c is LocaleCode => c !== null);
        if (enabled.length > 0) {
          setEnabledLocales(Array.from(new Set(enabled)));
        }
        const resolved = normalizeLocale(prefs.locale);
        if (!resolved) return;
        // Respect explicit ?locale=, user profile pref, or cookie over local fallback
        if (prefs.source === 'query' || prefs.source === 'user' || prefs.source === 'cookie') {
          setLocaleState(resolved);
          try {
            localStorage.setItem(STORAGE_KEY, resolved);
          } catch {
            // ignore
          }
        }
      })
      .catch(() => {
        // Stay on locally detected locale if offline or older server
      });
  }, []);

  const setLocale = useCallback(async (next: LocaleCode) => {
    setLocaleState(next);
    document.documentElement.lang = next;
    try {
      localStorage.setItem(STORAGE_KEY, next);
    } catch {
      // ignore
    }
    try {
      await apiJSON('/api/v1/ui/prefs', {
        method: 'POST',
        body: JSON.stringify({ locale: next }),
      });
    } catch {
      // Best-effort persistence; local state already updated
    }
  }, []);

  const t = useCallback(
    (key: TranslationKey, vars?: Record<string, string | number>): string => {
      const cat = CATALOGS[locale] ?? CATALOGS.en;
      const raw = cat[key] ?? CATALOGS.en[key] ?? key;
      if (!vars) return raw;
      return raw.replace(/\{(\w+)\}/g, (_, k: string) =>
        vars[k] !== undefined && vars[k] !== null ? String(vars[k]) : `{${k}}`,
      );
    },
    [locale],
  );

  const tStatus = useCallback(
    (status: string): string => {
      const key = `enum.status.${status}` as TranslationKey;
      const cat = CATALOGS[locale] ?? CATALOGS.en;
      return cat[key] ?? status;
    },
    [locale],
  );

  const formatDate = useCallback(
    (iso?: string | null): string => {
      if (!iso) return '—';
      const d = new Date(iso);
      if (Number.isNaN(d.getTime())) return iso;
      return new Intl.DateTimeFormat(locale, {
        dateStyle: 'short',
        timeStyle: 'medium',
      }).format(d);
    },
    [locale],
  );

  const formatNumber = useCallback(
    (n: number): string => new Intl.NumberFormat(locale).format(n),
    [locale],
  );

  const value = useMemo<I18nContextValue>(
    () => ({
      locale,
      enabledLocales,
      setLocale,
      t,
      tStatus,
      formatDate,
      formatNumber,
    }),
    [locale, enabledLocales, setLocale, t, tStatus, formatDate, formatNumber],
  );

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

export function useI18n(): I18nContextValue {
  const ctx = useContext(I18nContext);
  if (!ctx) {
    throw new Error('useI18n must be used within I18nProvider');
  }
  return ctx;
}

export type { TranslationKey };
