import { Hint } from './ui/tooltip';
import { useLayoutEffect, useMemo, useRef, useState } from 'react';
import { CheckSquare, X } from 'lucide-react';
import { api } from '../api';
import { interpolate, useI18n } from '../i18n';
import { useArchive } from '../hooks/useArchive';
import type { ArchiveEntry, Batch } from '../types';
import { canCancelJob, isTerminalStatus } from '../utils';
import { Button } from './ui/button';
import {
  Dialog,
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from './ui/dialog';
import { errMessage, useFeedback } from './ui/feedback';

type Operation = 'retry' | 'cancel';
interface Pending {
  action: Operation;
  targets: ArchiveEntry[];
}

export function useJobSelection(active: ArchiveEntry[], batches: Batch[], onRefresh: () => void,
  archived: boolean, query: string, revision: string) {
  const { t } = useI18n();
  const feedback = useFeedback();
  const [ids, setIds] = useState<Set<string> | null>(null);
  const [pending, setPending] = useState<Pending | null>(null);
  // The identity list is needed only when selecting across unloaded pages.
  const entries = useArchive('selection', archived && !!ids, query, revision, !!ids);
  const [sending, setSending] = useState(false);
  const working = sending || entries.loading;
  const jobs = useMemo(() => {
    if (!ids) return [];
    const byID = new Map(batches.map(b => [b.id, b]));
    const eligible = (job: ArchiveEntry, archived: boolean) => {
      const batch = byID.get(job.batch_id);
      return batch && !batch.purge_pending && !!batch.archived === archived;
    };
    return [...active.filter(j => eligible(j, false)), ...entries.rows.filter(j => eligible(j, true))];
  }, [active, batches, entries.rows, !!ids]);
  const [errors, setErrors] = useState<string[]>([]);
  const latest = useRef(new Map<string, ArchiveEntry>());
  useLayoutEffect(() => {
    if (pending) latest.current = new Map(jobs.map((j) => [j.id, j]));
    else latest.current.clear();
  }, [jobs, pending]);
  const selected = ids ? jobs.filter((job) => ids.has(job.id)) : [];

  function toggle(group: ArchiveEntry[]) {
    setIds((prev) => {
      const next = new Set(prev);
      const remove = group.every((job) => next.has(job.id));
      for (const job of group) {
        if (remove) next.delete(job.id);
        else next.add(job.id);
      }
      return next;
    });
  }

  async function run() {
    if (!pending || working) return;
    const { action, targets } = pending;
    setSending(true);
    setErrors([]);
    const successful = new Set<string>();
    const failures: string[] = [];
    // Preserve the confirmed scope even when filters, status or current attempts change.
    for (let i = 0; i < targets.length; i += 4) {
      await Promise.all(
        targets.slice(i, i + 4).map(async (job) => {
          try {
            const current = latest.current.get(job.id);
            if (
              !current ||
              current.attempt !== job.attempt ||
              current.status !== job.status ||
              current.execution_id !== job.execution_id
            ) {
              throw new Error(t.jobActions.changed);
            }
            if (action === 'retry') await api.retryJob(job.id);
            else await api.cancelJob(job.id);
            successful.add(job.id);
          } catch (error) {
            failures.push(`${job.batch_id} / ${job.name} · ${errMessage(error)}`);
          }
        }),
      );
    }
    const remaining = new Set(selected.filter((j) => !successful.has(j.id)).map((j) => j.id));
    setIds(remaining.size ? remaining : null);
    setErrors(failures);
    setPending(null);
    setSending(false);
    const summary = interpolate(t.jobActions.result, {
      sent: successful.size,
      failed: failures.length,
    });
    if (failures.length) feedback.error(summary);
    else feedback.success(summary);
    onRefresh();
  }

  return {
    entries,
    ids,
    selected,
    toggle,
    pending,
    setPending,
    working,
    errors,
    run,
    toggleMode() {
      setIds(ids ? null : new Set());
      setErrors([]);
    },
  };
}

type Selection = ReturnType<typeof useJobSelection>;

export function SelectionToggle({ selection }: { selection: Selection }) {
  const { t } = useI18n();
  const label = selection.ids ? t.jobActions.end : t.jobActions.select;
  return (
    <Hint text={label}>
      <Button
        variant={selection.ids ? 'secondary' : 'outline'}
        size="icon"
        className="pointer-coarse:size-9"
        aria-label={label}
        aria-pressed={Boolean(selection.ids)}
        onClick={selection.toggleMode}
        disabled={selection.working}
      >
        {selection.ids ? <X className="h-4 w-4" /> : <CheckSquare className="h-4 w-4" />}
      </Button>
    </Hint>
  );
}

export function SelectionBar({ selection, matches }: { selection: Selection; matches: ArchiveEntry[] }) {
  const { t } = useI18n();
  const a = t.jobActions;
  const { ids, selected, working, toggle, pending, setPending, run, errors } = selection;
  if (!ids) return null;
  const retry = selected.filter((j) => isTerminalStatus(j.status));
  const cancel = selected.filter((j) => canCancelJob(j.status));
  const title = pending?.action === 'retry' ? a.retry : a.cancel;
  const matchingSelected = matches.filter((j) => ids.has(j.id)).length;
  const hidden = selected.length - matchingSelected;
  return (
    <div className="shrink-0 rounded-lg bg-[var(--accent-soft)] p-1.5 text-xs">
      <div className="flex flex-wrap items-center gap-1">
        <Button
          size="xs"
          variant="ghost"
          disabled={working || !matches.length}
          onClick={() => toggle(matches)}
        >
          {matchingSelected === matches.length && matches.length
            ? a.unselectMatches
            : a.selectMatches}
        </Button>
        <span className="mr-auto px-1 tabular-nums">
          {interpolate(a.selected, { count: selected.length })}
          {hidden > 0 && interpolate(a.hidden, { count: hidden })}
        </span>
        <Button
          size="xs"
          variant="outline"
          disabled={working || !retry.length}
          onClick={() => setPending({ action: 'retry', targets: retry })}
        >
          {a.retry} ({retry.length})
        </Button>
        <Button
          size="xs"
          variant="destructive"
          disabled={working || !cancel.length}
          onClick={() => setPending({ action: 'cancel', targets: cancel })}
        >
          {a.cancel} ({cancel.length})
        </Button>
      </div>
      {errors.length > 0 && (
        <ul
          role="alert"
          className="max-h-16 overflow-y-auto break-all px-2 pt-1 text-[var(--danger-text)]"
        >
          {errors.map((error, i) => (
            <li key={i}>{error}</li>
          ))}
        </ul>
      )}
      <Dialog
        open={Boolean(pending)}
        onOpenChange={(open) => {
          if (!open && !working) setPending(null);
        }}
      >
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>
              {title} ({pending?.targets.length})
            </DialogTitle>
            <DialogDescription>
              {pending?.action === 'retry' ? a.retryConfirm : a.cancelConfirm}
            </DialogDescription>
          </DialogHeader>
          <DialogBody>
            <ul className="space-y-1 break-all text-xs">
              {pending?.targets.map((j) => (
                <li key={j.id}>
                  {j.batch_id} / {j.name} · {t.status[j.status]} · {j.id}
                </li>
              ))}
            </ul>
          </DialogBody>
          <DialogFooter>
            <Button variant="outline" disabled={working} onClick={() => setPending(null)}>
              {t.common.cancel}
            </Button>
            <Button
              variant={pending?.action === 'cancel' ? 'destructive' : 'default'}
              disabled={working}
              onClick={run}
            >
              {working ? a.working : title}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
