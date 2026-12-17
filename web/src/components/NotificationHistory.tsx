import { Hint } from './ui/tooltip';
import { Fragment, useCallback, useEffect, useState } from 'react';
import { Archive, ArchiveRestore, Bell, ChevronDown, ChevronRight, RefreshCw } from 'lucide-react';
import { api } from '../api';
import { interpolate, useI18n } from '../i18n';
import type { NotificationLog } from '../types';
import { formatTimestamp } from '../utils';
import { Alert } from './ui/alert';
import { Badge } from './ui/badge';
import { Button } from './ui/button';
import { Card } from './ui/card';
import { errMessage, useFeedback } from './ui/feedback';
import { LoadingState } from './ui/loading-state';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from './ui/table';

const pageSize = 100;

function preview({ error, payload }: NotificationLog): string {
  if (error) return error;
  if (!payload) return '—';
  try {
    const message = JSON.parse(payload)?.message;
    if (typeof message === 'string' && message) return message;
  } catch {
    // Keep non-JSON records inspectable.
  }
  return payload;
}

interface Props {
  archived: boolean;
  saving: boolean;
  setSaving: (value: boolean) => void;
  onOpenJob?: (jobId: string) => void;
  onOpenBatch?: (batchId: string) => void;
}

export function NotificationHistory({ archived, saving, setSaving, onOpenJob, onOpenBatch }: Props) {
  const { t } = useI18n();
  const feedback = useFeedback();
  const [history, setHistory] = useState<(NotificationLog & { preview: string })[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [expandedRow, setExpandedRow] = useState<number | null>(null);
  const [hasMore, setHasMore] = useState(false);

  const load = useCallback(
    async (beforeId?: number) => {
      setLoading(true);
      setError('');
      try {
        // Read one extra receipt to check for another page. IDs stay stable
        // while other users archive rows or new deliveries arrive.
        const logs = await api.listNotifications(archived, pageSize + 1, beforeId);
        const page = logs.slice(0, pageSize).map((item) => ({ ...item, preview: preview(item) }));
        setHistory((rows) => (beforeId ? [...rows, ...page] : page));
        setHasMore(logs.length > pageSize);
      } catch (err) {
        setError(errMessage(err));
      } finally {
        setLoading(false);
      }
    },
    [archived],
  );

  useEffect(() => {
    load();
  }, [load]);

  const move = async (ids: number[]) => {
    setSaving(true);
    try {
      await api.setNotificationsArchived(ids, !archived);
      const removed = new Set(ids);
      setHistory((rows) => rows.filter(({ id }) => !removed.has(id)));
      if (ids.length === history.length) {
        setHasMore(false);
        await load();
      }
    } catch (err) {
      feedback.error(errMessage(err));
    } finally {
      setSaving(false);
    }
  };

  const deliveryStates = {
    pending: ['warning', t.notifiers.statusPending],
    skipped: ['muted', t.notifiers.statusSkipped],
    expired: ['muted', t.notifiers.statusExpired],
    failed: ['destructive', t.notifiers.statusFailed],
    sent: ['success', t.notifiers.statusSent],
  } as const;
  const eventNames = new Map([
    ['batch_summary', t.notifiers.eventSummary],
    ['failure_batch', t.notifiers.eventFailure],
    ['job_done', t.notifiers.eventJob],
    ['test', t.notifiers.test],
  ]);
  const busy = loading || saving;
  const ActionIcon = archived ? ArchiveRestore : Archive;
  const rowAction = archived ? t.notifiers.restoreOne : t.notifiers.archiveOne;
  const bulkAction = interpolate(archived ? t.notifiers.restoreShown : t.notifiers.archiveShown, {
    count: history.length,
  });

  return (
    <>
      <div className="flex items-center justify-end gap-1.5 @max-[296px]:col-span-2">
        {history.length > 1 && (
          <Hint text={bulkAction}>
            <Button
              variant="outline"
              aria-label={bulkAction}
              className="@max-[480px]:gap-1 @max-[480px]:px-1.5"
              onClick={async () => {
                if (!archived) {
                  const ok = await feedback.confirm({
                    title: interpolate(t.notifiers.archiveShownConfirm, { count: history.length }),
                    confirmLabel: bulkAction,
                  });
                  if (!ok) return;
                }
                void move(history.map(({ id }) => id));
              }}
              disabled={busy}
            >
              <ActionIcon className="size-3.5" />
              <span className="@max-[480px]:hidden">{bulkAction}</span>
              <span className="tabular-nums @min-[480px]:hidden">{history.length}</span>
            </Button>
          </Hint>
        )}
        <Hint text={t.notifiers.refreshHistory}>
          <Button
            variant="outline"
            size="icon"
            aria-label={t.notifiers.refreshHistory}
            onClick={() => load()}
            disabled={busy}
          >
            <RefreshCw className={`size-3.5 ${loading ? 'animate-spin' : ''}`} />
          </Button>
        </Hint>
      </div>
      <div className="col-span-2 min-h-0 space-y-3 overflow-y-auto pb-2">
        {error && <Alert tone="danger">{error}</Alert>}
        {!history.length && loading && <LoadingState />}
        {!history.length && !loading && !error && (
          <Card className="border-dashed px-6 py-12 text-center">
            {archived ? (
              <Archive className="mx-auto size-6 text-[var(--text-muted)]" />
            ) : (
              <Bell className="mx-auto size-6 text-[var(--text-muted)]" />
            )}
            <p className="mt-2 text-sm font-medium text-[var(--text-secondary)]">
              {archived ? t.notifiers.archiveEmpty : t.notifiers.historyEmpty}
            </p>
            {!archived && (
              <p className="mt-1 text-xs text-[var(--text-muted)]">
                {t.notifiers.historyEmptyDesc}
              </p>
            )}
          </Card>
        )}
        {history.length > 0 && (
          <Card className="overflow-hidden">
            <Table className="table-fixed [overflow-wrap:anywhere] @max-[640px]:block">
              <TableHeader className="@max-[640px]:sr-only">
                <TableRow>
                  <TableHead className="w-10" />
                  <TableHead className="w-36">{t.notifiers.colTime}</TableHead>
                  <TableHead className="w-[13%]">{t.notifiers.colChannel}</TableHead>
                  <TableHead className="w-[21%]">{t.notifiers.colTarget}</TableHead>
                  <TableHead className="w-[14%]">{t.notifiers.colEvent}</TableHead>
                  <TableHead className="w-20">{t.notifiers.colStatus}</TableHead>
                  <TableHead className="@max-[850px]:hidden">{t.notifiers.colDetails}</TableHead>
                  <TableHead className="w-11">
                    <span className="sr-only">{rowAction}</span>
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody className="@max-[640px]:block">
                {history.map((item) => {
                  const isExpanded = expandedRow === item.id;
                  const [variant, statusLabel] = deliveryStates[item.status];
                  const hasDetails = Boolean(item.payload || item.error);
                  return (
                    <Fragment key={item.id}>
                      <TableRow
                        onClick={() => hasDetails && setExpandedRow(isExpanded ? null : item.id)}
                        className={`font-mono text-[11px] text-[var(--text-secondary)]
                          @max-[640px]:grid @max-[640px]:grid-cols-[1.75rem_minmax(0,1fr)_auto_2rem] @max-[640px]:items-center
                          @max-[640px]:gap-x-2 @max-[640px]:gap-y-1 @max-[640px]:py-2.5 @max-[640px]:pr-1.5 @max-[640px]:pl-1
                          @max-[640px]:[&>td]:p-0 ${hasDetails ? 'cursor-pointer' : ''}`}
                      >
                        <TableCell className="py-1 pr-0 pl-2 text-[var(--text-muted)] @max-[640px]:row-span-3 @max-[640px]:row-start-1 @max-[640px]:col-start-1">
                          {hasDetails && (
                            <Button
                              type="button"
                              variant="ghost"
                              size="icon-sm"
                              aria-label={`${t.notifiers.colDetails} · ${item.notifier_name} · ${formatTimestamp(item.created_at)}`}
                              aria-expanded={isExpanded}
                            >
                              {isExpanded ? (
                                <ChevronDown className="h-3.5 w-3.5" />
                              ) : (
                                <ChevronRight className="h-3.5 w-3.5" />
                              )}
                            </Button>
                          )}
                        </TableCell>
                        <TableCell className="whitespace-nowrap @max-[640px]:col-start-2 @max-[640px]:row-start-2 @max-[640px]:text-[var(--text-muted)]">
                          {formatTimestamp(item.created_at)}
                        </TableCell>
                        <TableCell className="font-semibold text-[var(--text-primary)] @max-[640px]:col-start-2 @max-[640px]:row-start-1 @max-[640px]:text-xs">
                          {item.notifier_name || '—'}
                        </TableCell>
                        <TableCell className="@max-[640px]:col-span-3 @max-[640px]:col-start-2 @max-[640px]:row-start-3">
                          {item.batch_id ? (
                            onOpenBatch ? (
                              <button
                                type="button"
                                onClick={(e) => {
                                  e.stopPropagation();
                                  onOpenBatch(item.batch_id!);
                                }}
                                className="cursor-pointer text-left text-[var(--accent)] hover:underline"
                              >
                                {item.batch_id}
                              </button>
                            ) : (
                              item.batch_id
                            )
                          ) : (
                            !item.job_id && '—'
                          )}
                          {item.batch_id && item.job_id && ' / '}
                          {item.job_id &&
                            (onOpenJob ? (
                              <button
                                type="button"
                                onClick={(e) => {
                                  e.stopPropagation();
                                  onOpenJob(item.job_id!);
                                }}
                                className="inline-block max-w-full cursor-pointer text-left text-[var(--accent)] hover:underline"
                              >
                                {item.job_id}
                              </button>
                            ) : (
                              <span className="inline-block max-w-full">{item.job_id}</span>
                            ))}
                        </TableCell>
                        <TableCell className="font-sans @max-[640px]:col-start-3 @max-[640px]:row-start-2 @max-[640px]:max-w-20 @max-[640px]:text-right">
                          {eventNames.get(item.event_type) ?? item.event_type}
                        </TableCell>
                        <TableCell className="font-sans @max-[640px]:col-start-3 @max-[640px]:row-start-1 @max-[640px]:text-right">
                          <Badge variant={variant}>
                            {item.event_type === 'test' && item.status === 'sent' ? t.notifiers.testPassed : statusLabel}
                          </Badge>
                        </TableCell>
                        <TableCell className="truncate font-sans text-[var(--text-muted)] @max-[850px]:hidden">
                          {isExpanded ? null : item.preview}
                        </TableCell>
                        <TableCell className="px-1 py-0 text-center @max-[640px]:col-start-4 @max-[640px]:row-start-1 @max-[640px]:row-span-2">
                          <Hint text={rowAction}>
                            <Button
                              variant="ghost"
                              size="icon-sm"
                              className="text-[var(--text-muted)] pointer-coarse:size-8"
                              disabled={busy}
                              aria-label={`${rowAction} · ${item.notifier_name || item.id} · ${formatTimestamp(item.created_at)}`}
                              onClick={(e) => {
                                e.stopPropagation();
                                move([item.id]);
                              }}
                            >
                              <ActionIcon className="size-3.5" />
                            </Button>
                          </Hint>
                        </TableCell>
                      </TableRow>
                      {isExpanded && hasDetails && (
                        <TableRow
                          key={`${item.id}-details`}
                          className="bg-[var(--bg-subtle)]/40 @max-[640px]:block"
                        >
                          <TableCell colSpan={8} className="p-3 @max-[640px]:block">
                            <div className="space-y-2">
                              {item.error && (
                                <div className="rounded-md border border-[var(--danger-border)] bg-[var(--danger-soft)] px-2.5 py-1.5 font-mono text-[11px] text-[var(--danger-text)]">
                                  {item.error}
                                </div>
                              )}
                              {item.payload && (
                                <pre className="max-h-40 overflow-auto whitespace-pre-wrap rounded-md border border-[var(--border-hairline)] bg-[var(--code-bg)] p-2.5 font-mono text-[11px] text-[var(--text-primary)]">
                                  {item.payload}
                                </pre>
                              )}
                            </div>
                          </TableCell>
                        </TableRow>
                      )}
                    </Fragment>
                  );
                })}
              </TableBody>
            </Table>
          </Card>
        )}
        {hasMore && (
          <div className="flex justify-center">
            <Button variant="outline" disabled={busy} onClick={() => load(history.at(-1)?.id)}>
              {t.notifiers.loadMore}
            </Button>
          </div>
        )}
      </div>
    </>
  );
}
