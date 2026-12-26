import { useEffect, useMemo, useState } from 'react';
import { api, type ArchiveViews } from '../api';
import { errMessage } from '../utils';

// A new query cancels the previous read, including its debounce timer.
// A revision changes when archived batches change, not on progress events.
export function useArchive<K extends keyof ArchiveViews>(
  view: K, enabled: boolean, query: string, revision = '', retain = false,
) {
  const [rows, setRows] = useState<ArchiveViews[K][]>([]);
  const [error, setError] = useState('');
  const [retry, setRetry] = useState(0);
  const key = useMemo(() => ({ query, revision, retry }), [query, revision, retry]);
  const [finished, setFinished] = useState<typeof key>();
  useEffect(() => {
    if (!enabled) {
      setFinished(undefined);
      if (!retain) setRows(prev => prev.length ? [] : prev);
      return;
    }
    const request = new AbortController();
    setError('');
    const timer = window.setTimeout(async () => {
      try {
        const result = await api.archive(view, query, request.signal);
        if (!request.signal.aborted) setRows(result);
      } catch (err) {
        if (!request.signal.aborted) setError(errMessage(err));
      } finally {
        if (!request.signal.aborted) setFinished(key);
      }
    }, new URLSearchParams(query).get('q') ? 180 : 0);
    return () => { window.clearTimeout(timer); request.abort(); };
  }, [enabled, view, query, key, retain]);
  const loading = enabled && finished !== key;
  return { rows, loading, error: enabled && !loading && error, reload: () => setRetry(n => n + 1) };
}
