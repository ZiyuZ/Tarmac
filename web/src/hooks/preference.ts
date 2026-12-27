import { useSyncExternalStore, type SetStateAction } from 'react';

// One value per browser preference, shared by mounted views and other tabs.
// Keep the in-memory value usable when the browser denies storage access.
export function createPreference<T>(key: string, fallback: T, decode: (raw: string) => T = JSON.parse) {
  function read() {
    try {
      const raw = localStorage.getItem(key);
      if (raw !== null) {
        const value = decode(raw);
        if (value != null && typeof value === typeof fallback) return value;
      }
    } catch {
      // Missing storage or malformed local data.
    }
    return fallback;
  }

  let value = read();
  const listeners = new Set<() => void>();
  const snapshot = () => value;
  function subscribe(notify: () => void) {
    listeners.add(notify);
    return () => { listeners.delete(notify); };
  }
  function publish(next: T) {
    value = next;
    listeners.forEach(notify => notify());
  }
  function set(update: SetStateAction<T>) {
    const next = typeof update === 'function' ? (update as (prev: T) => T)(value) : update;
    try {
      localStorage.setItem(key, typeof next === 'string' ? next : JSON.stringify(next));
    } catch {
      // The preference still applies to this tab.
    }
    publish(next);
  }

  window.addEventListener('storage', event => {
    if (event.key === key || event.key === null) publish(read());
  });

  return function usePreference() {
    return [useSyncExternalStore(subscribe, snapshot), set] as const;
  };
}
