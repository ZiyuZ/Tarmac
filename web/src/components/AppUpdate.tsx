import { useEffect, useState } from 'react';
import { RefreshCw, X } from 'lucide-react';
import { useI18n } from '../i18n';
import { Button } from './ui/button';

function entry(document: Document) {
  const script = document.querySelector('script[type="module"][src]')?.getAttribute('src');
  if (!script || !document.querySelector('link[rel="manifest"]')) return;
  const styles = Array.from(document.querySelectorAll('link[data-launch-style]'), (link) => link.getAttribute('href'));
  return [script, ...styles].join('\n');
}

// Compare the deployed entry bundle on return, without polling or refreshing
// a user's open forms. A failed check leaves the current session untouched.
export function AppUpdate() {
  const { t } = useI18n();
  const [available, setAvailable] = useState(false);

  useEffect(() => {
    if (!import.meta.env.PROD) return;
    let lastCheck = -Infinity;
    let found = false;
    const check = async () => {
      if (document.hidden || found || performance.now() - lastCheck < 300_000) return;
      lastCheck = performance.now();
      try {
        const res = await fetch('/', {
          cache: 'no-store',
          redirect: 'error',
          signal: AbortSignal.timeout(8000),
        });
        if (!res.ok || !res.headers.get('Content-Type')?.includes('text/html')) return;
        const next = entry(new DOMParser().parseFromString(await res.text(), 'text/html'));
        if (next && next !== entry(document)) {
          found = true;
          setAvailable(true);
        }
      } catch {
        // A later foreground or reconnect event can retry.
      }
    };
    document.addEventListener('visibilitychange', check);
    window.addEventListener('online', check);
    return () => {
      document.removeEventListener('visibilitychange', check);
      window.removeEventListener('online', check);
    };
  }, []);

  if (!available) return null;
  return (
    <div
      role="status"
      className="fixed bottom-20 right-3 z-40 flex max-w-[calc(100vw-1.5rem)] items-center gap-2 rounded-xl border border-[var(--border-hairline)] bg-[var(--bg-surface)] py-2 pl-3 pr-2 text-xs shadow-lg sm:bottom-4 sm:right-4"
    >
      <RefreshCw className="size-3.5 shrink-0 text-[var(--text-muted)]" />
      {t.settings.updateAvailable}
      <Button size="sm" onClick={() => window.location.reload()}>{t.settings.reload}</Button>
      <Button variant="ghost" size="icon-sm" aria-label={t.common.close} onClick={() => setAvailable(false)}>
        <X className="size-3.5" />
      </Button>
    </div>
  );
}
