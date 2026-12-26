import { useEffect, useRef } from 'react';
import { Button } from './button';

// The button also supports keyboard navigation and browsers without an observer.
export function LoadMore({ label, load }: { label: string; load: () => void }) {
  const ref = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    if (!ref.current || !window.IntersectionObserver) return;
    let active = true;
    const observer = new IntersectionObserver(([entry]) => {
      if (active && entry.isIntersecting) {
        observer.disconnect();
        load();
      }
    }, { rootMargin: '200px' });
    observer.observe(ref.current);
    return () => { active = false; observer.disconnect(); };
  }, [load]);
  return <Button ref={ref} className="w-full" variant="ghost" onClick={load}>{label}</Button>;
}
