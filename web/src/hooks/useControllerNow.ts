import { useEffect, useState } from 'react';
import { controllerNow } from '../clock';

const listeners = new Set<() => void>();
let timer: number | null = null;

function subscribe(listener: () => void) {
  listeners.add(listener);
  if (timer === null) {
    timer = window.setInterval(() => {
      for (const fn of listeners) fn();
    }, 1000);
  }
  return () => {
    listeners.delete(listener);
    if (listeners.size === 0 && timer !== null) {
      window.clearInterval(timer);
      timer = null;
    }
  };
}

/** Shared 1-second controller clock ticker while `active` is true. */
export function useControllerNow(active: boolean): number | undefined {
  const [now, setNow] = useState(controllerNow);
  useEffect(() => {
    if (!active) return;
    setNow(controllerNow());
    return subscribe(() => setNow(controllerNow()));
  }, [active]);
  return now;
}
