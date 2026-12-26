import { useEffect, useState, type ReactNode } from 'react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type { Job } from '../types';
import { errMessage } from '../utils';
import { ErrorState } from './ui/ErrorState';
import { LoadMore } from './ui/LoadMore';
import { LoadingState } from './ui/loading-state';

// A batch is immutable while archived. The parent keys this component by
// query and status, so a changed filter or a collapse discards prior pages.
export function ArchivedJobs({ query, total, render }: {
  query: string;
  total: number;
  render: (job: Job) => ReactNode;
}) {
  const { t } = useI18n();
  const [jobs, setJobs] = useState<Job[]>([]);
  const [offset, setOffset] = useState(0);
  const [exhausted, setExhausted] = useState(false);
  const [error, setError] = useState('');
  const [retry, setRetry] = useState(0);
  useEffect(() => {
    const request = new AbortController();
    setError('');
    api.archive('page', query + '&offset=' + offset, request.signal).then((page) => {
      if (request.signal.aborted) return;
      if (!page.length) setExhausted(true);
      else setJobs(prev => prev.concat(page));
    }).catch((err) => {
      if (!request.signal.aborted) setError(errMessage(err));
    });
    return () => request.abort();
  }, [query, offset, retry]);
  return (
    <>
      {jobs.map(render)}
      {error ? <ErrorState message={error} retry={() => setRetry(n => n + 1)} />
        : !exhausted && jobs.length < total && (jobs.length === offset
          ? <LoadingState variant="logs" />
          : <LoadMore label={t.batches.loadMoreJobs} load={() => setOffset(jobs.length)} />)}
    </>
  );
}
