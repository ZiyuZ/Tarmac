import { useCallback, useEffect, useState } from 'react';

export type NavTab = 'batches' | 'nodes' | 'resources' | 'notifiers' | 'settings';

export interface AppRoute {
  nav: NavTab;
  jobId: string | null;
}

const VALID_TABS = new Set<NavTab>(['batches', 'nodes', 'resources', 'notifiers', 'settings']);

export function parseHashRoute(hash: string): AppRoute {
  const raw = hash.replace(/^#/, '').split('?')[0].replace(/^\/+|\/+$/g, '');
  if (!raw) return { nav: 'batches', jobId: null };
  const parts = raw.split('/').map((p) => {
    try {
      return decodeURIComponent(p);
    } catch {
      return p;
    }
  });
  if (parts[0] === 'jobs' && parts[1]) {
    return { nav: 'batches', jobId: parts[1] };
  }
  if (VALID_TABS.has(parts[0] as NavTab)) {
    return { nav: parts[0] as NavTab, jobId: null };
  }
  return { nav: 'batches', jobId: null };
}

export function formatHashRoute(route: AppRoute): string {
  if (route.nav === 'batches' && route.jobId) {
    return `#/jobs/${encodeURIComponent(route.jobId)}`;
  }
  return `#/${route.nav}`;
}

export function useRoute() {
  const [route, setRouteState] = useState<AppRoute>(() => parseHashRoute(window.location.hash));

  useEffect(() => {
    const sync = () => setRouteState(parseHashRoute(window.location.hash));
    window.addEventListener('hashchange', sync);
    window.addEventListener('popstate', sync);
    return () => {
      window.removeEventListener('hashchange', sync);
      window.removeEventListener('popstate', sync);
    };
  }, []);

  const pushRoute = useCallback((next: AppRoute, replace = false) => {
    const targetHash = formatHashRoute(next);
    setRouteState(next);
    if (window.location.hash !== targetHash) {
      if (replace) {
        window.history.replaceState(null, '', targetHash);
      } else {
        window.history.pushState(null, '', targetHash);
      }
    }
  }, []);

  const setNav = useCallback(
    (nav: NavTab) => {
      pushRoute({ nav, jobId: null });
    },
    [pushRoute],
  );

  const setSelectedJobId = useCallback(
    (jobId: string | null) => {
      pushRoute({ nav: 'batches', jobId });
    },
    [pushRoute],
  );

  return {
    nav: route.nav,
    selectedJobId: route.jobId,
    setNav,
    setSelectedJobId,
    pushRoute,
  };
}
