import { useEffect, useMemo, useState } from 'react';
import { AlertTriangle, LoaderCircle, Trash2 } from 'lucide-react';
import { api } from '../api';
import { interpolate, useI18n } from '../i18n';
import type { Batch, Job, PurgeResult } from '../types';
import { formatBytes, formatRelativeTime } from '../utils';
import { Alert } from './ui/alert';
import { LoadMore } from './ui/LoadMore';
import { Button } from './ui/button';
import { ConfirmPopover } from './ui/ConfirmPopover';
import { Dialog, DialogBody, DialogContent, DialogDescription, DialogHeader, DialogTitle } from './ui/dialog';
import { errMessage, useFeedback } from './ui/feedback';

interface Props {
  batches: Batch[];
  archiveSummaries: ReadonlyMap<string, { name: string; count: number }>;
  jobs: Pick<Job, 'name' | 'batch_id'>[];
  onClose: () => void;
  onRefresh: () => void;
}

export function BatchPurgeDialog({ batches, jobs, archiveSummaries, onClose, onRefresh }: Props) {
  const { t, lang } = useI18n();
  const p = t.purge;
  const feedback = useFeedback();
  // Freeze selection at preview time. New archives must never join a confirmed purge.
  const [limit, setLimit] = useState(40);
  const [selection, setSelection] = useState(new Set<string>());
  const [ids, setIds] = useState<string[] | null>(() => batches.length === 1 ? [batches[0].id] : null);
  const [rows, setRows] = useState<PurgeResult[]>([]);
  const [failure, setError] = useState('');
  const [mismatch, setMismatch] = useState(false);
  const error = mismatch ? p.mismatch : failure;
  const [sending, setSending] = useState(false);
  const [finished, setFinished] = useState(false);
  const summaries = useMemo(() => {
    const byBatch = new Map<string, { name: string; count: number }>();
    for (const job of jobs) {
      const summary = byBatch.get(job.batch_id);
      if (summary) summary.count++;
      else byBatch.set(job.batch_id, { name: job.name, count: 1 });
    }
    return byBatch;
  }, [jobs]);

  function batchLabel(id: string) {
    const summary = summaries.get(id) ?? archiveSummaries.get(id);
    return (
      <span className="min-w-0 flex-1">
        <span className="break-all font-mono">{id}</span>
        {!finished && summary && (
          <span className="flex items-center gap-1 text-[11px] text-[var(--text-muted)]">
            <span className="truncate">{summary.name}</span>
            {summary.count > 1 && <span className="shrink-0">· {interpolate(p.more, { count: summary.count - 1 })}</span>}
          </span>
        )}
      </span>
    );
  }

  useEffect(() => {
    if (!ids || finished) return;
    const controller = new AbortController();
    api.previewPurge(ids, controller.signal)
      .then(({ batches }) => {
        if (controller.signal.aborted) return;
        const returned = new Set(batches.map((row) => row.id));
        if (ids.length !== batches.length || ids.some((id) => !returned.has(id))) {
          setMismatch(true);
          return;
        }
        setRows(batches);
      })
      .catch((err) => {
        if (!controller.signal.aborted) setError(errMessage(err));
      });
    return () => controller.abort();
  }, [ids, finished]);

  const ready = rows.filter((row): row is PurgeResult & { token: string } =>
    row.status === 'preview' && !!row.token);
  const forceRow = !finished && rows.length === 1 && rows[0].status === 'blocked'
    && rows[0].force_token ? rows[0] : null;
  const bytes = ready.reduce((sum, row) => sum + row.bytes, 0);
  const incomplete = ready.some((row) => row.error);
  const deleted = rows.filter((row) => row.status === 'deleted').length;
  const all = selection.size === batches.length;

  async function submit(force = false) {
    if (sending || error) return;
    const tokens = force
      ? forceRow?.force_token && { [forceRow.id]: forceRow.force_token }
      : Object.fromEntries(ready.map(({ id, token }) => [id, token]));
    if (!tokens || !Object.keys(tokens).length) return;
    setSending(true);
    try {
      const { batches: results } = await api.purgeBatches(tokens, force);
      if (results.length === Object.keys(tokens).length && results.every((row) => row.status === 'deleted')) {
        feedback.success(interpolate(p.deleted, { count: results.length }));
        onClose();
      } else {
        setRows(results);
        setFinished(true);
      }
    } catch (err) {
      setError(errMessage(err));
    } finally {
      setSending(false);
      onRefresh();
    }
  }

  return (
    <Dialog open onOpenChange={(open) => { if (!open && !sending) onClose(); }}>
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            {ids && !finished && <AlertTriangle className="h-4 w-4 shrink-0 text-[var(--danger-text)]" />}
            {finished ? p.outcome : forceRow ? p.force : ids ? p.review : p.manage}
          </DialogTitle>
          <DialogDescription>
            {finished ? interpolate(p.deleted, { count: deleted }) : forceRow ? p.forceWarning : ids ? p.warning : p.scope}
          </DialogDescription>
        </DialogHeader>

        {!ids ? (
          <>
            <label className="mx-5 flex cursor-pointer items-center gap-2 border-b border-[var(--border-hairline)] py-3 text-xs font-medium">
              <input type="checkbox" checked={all}
                ref={(el) => { if (el) el.indeterminate = !all && selection.size > 0; }}
                onChange={() => setSelection(new Set(all ? [] : batches.map((b) => b.id)))} />
              {p.all} ({batches.length})
            </label>
            <DialogBody className="py-1.5 text-xs max-sm:px-5">
              {batches.slice(0, limit).map((batch) => (
                <label key={batch.id} className="flex cursor-pointer items-center gap-2 py-2">
                  <input type="checkbox" checked={selection.has(batch.id)}
                    onChange={() => {
                      const next = new Set(selection);
                      if (next.has(batch.id)) next.delete(batch.id);
                      else next.add(batch.id);
                      setSelection(next);
                    }} />
                  {batchLabel(batch.id)}
                  {batch.purge_pending ? (
                    <span className="text-[var(--warning-text)]">{p.pending}</span>
                  ) : !!batch.archived_at && (
                    <span className="text-[var(--text-muted)]">
                      {interpolate(p.archived, { time: formatRelativeTime(batch.archived_at, lang) })}
                    </span>
                  )}
                </label>
              ))}
              {batches.length > limit && (
                <LoadMore label={t.batches.loadMoreBatches} load={() => setLimit(limit + 40)} />
              )}
            </DialogBody>
          </>
        ) : (
          <DialogBody className="space-y-3 text-xs">
            {error && <Alert className="break-words">{error}</Alert>}
            {!rows.length && !error && (
              <div role="status" className="flex items-center gap-2 text-[var(--text-muted)]">
                <LoaderCircle className="h-4 w-4 motion-safe:animate-spin" />{p.scanning}
              </div>
            )}
            {ready.length > 0 && (
              <div className="flex items-center justify-between gap-3 font-medium">
                {incomplete ? p.known : p.estimate}
                <span className="tabular-nums">{formatBytes(bytes)}</span>
              </div>
            )}
            {(incomplete || rows.some((row) => row.status === 'pending')) && (
              <Alert tone="warning">{p.retryNotice}</Alert>
            )}
            <ul className="divide-y divide-[var(--border-hairline)]">
              {rows.map((row) => (
                <li key={row.id} className="space-y-1 py-2">
                  <div className="flex items-center justify-between gap-3">
                    {batchLabel(row.id)}
                    <span className="shrink-0 tabular-nums text-[var(--text-secondary)]">
                      {row.force_token || (row.status === 'preview' && row.token)
                        ? formatBytes(row.bytes)
                        : row.status === 'pending' ? p.pending : row.status === 'deleted' ? p.done : p.skipped}
                    </span>
                  </div>
                  {row.history_gaps?.length ? (
                    <div className="space-y-1.5 text-[var(--warning-text)]">
                      <p>{p.historyIncomplete}</p>
                      {row.history_gaps.map(gap => (
                        <div key={gap.job_id} className="flex items-baseline justify-between gap-2">
                          <span className="break-all font-mono text-[var(--text-secondary)]">{gap.name}</span>
                          <span className="shrink-0 tabular-nums">{interpolate(p.historyCount, { recorded: gap.recorded, total: gap.attempts })}</span>
                        </div>
                      ))}
                    </div>
                  ) : row.error && <p className="break-words text-[var(--warning-text)]">{row.force_token ? p.sharedOutput : row.error}</p>}
                  {row.force_token && !forceRow && <p className="text-[var(--text-muted)]">{p.forceSeparate}</p>}
                </li>
              ))}
            </ul>
          </DialogBody>
        )}

        <div className="flex flex-wrap justify-end gap-2 border-t border-[var(--border-hairline)] px-5 py-3">
          <Button variant="outline" size="sm" disabled={sending} onClick={onClose}>
            {finished ? t.common.close : t.common.cancel}
          </Button>
          {!ids ? (
            <Button size="sm" disabled={!selection.size} onClick={() => setIds([...selection])}>
              {p.preview} ({selection.size})
            </Button>
          ) : forceRow ? (
            <ConfirmPopover question={p.forceQuestion} name={forceRow.id} dismissLabel={t.common.cancel}
              confirmLabel={p.confirmForce} onConfirm={() => submit(true)}>
              <Button variant="destructive" size="sm" disabled={sending || !!error}>
                <Trash2 className="h-3.5 w-3.5" />
                {sending ? t.jobActions.working : p.force}
              </Button>
            </ConfirmPopover>
          ) : !finished && (
            <Button variant="destructive" size="sm" disabled={sending || !!error || !ready.length} onClick={() => submit()}>
              <Trash2 className="h-3.5 w-3.5 max-sm:hidden" />
              {sending ? t.jobActions.working : p.remove}
              {ready.length > 0 && ` (${ready.length})`}
            </Button>
          )}
        </div>
      </DialogContent>
    </Dialog>
  );
}
