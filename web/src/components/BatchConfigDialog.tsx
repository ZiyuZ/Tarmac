import { useState, type FormEvent } from 'react';
import { api, ApiError } from '../api';
import { batchConfig, batchPatch, notifierParts, parseSignedInt } from '../batchConfig';
import { useI18n } from '../i18n';
import type { Batch, BatchFailurePolicy, Notifier, NotifyPolicy } from '../types';
import { JobPolicies } from './new-job/JobPolicies';
import { StorageReadout } from './resources/StorageReadout';
import { Alert } from './ui/alert';
import { Switch } from './ui/switch';
import { RetentionDescription } from './TemporaryBadge';
import { Button } from './ui/button';
import { Dialog, DialogBody, DialogContent, DialogDescription, DialogHeader, DialogTitle } from './ui/dialog';
import { errMessage, useFeedback } from './ui/feedback';
import { FieldLabel, Input } from './ui/input';

interface Props {
  batch: Batch;
  notifiers: Notifier[];
  onClose: () => void;
  onRefresh: () => void;
}

export function BatchConfigDialog({ batch, notifiers, onClose, onRefresh }: Props) {
  const { t } = useI18n();
  const feedback = useFeedback();
  const [original] = useState(() => batchConfig(batch));
  const [onFailure, setOnFailure] = useState<BatchFailurePolicy | undefined>(original.on_failure);
  const [notifyOn, setNotifyOn] = useState<NotifyPolicy | undefined>(original.notify_on);
  const [notifierRef, setNotifierRef] = useState(original.notifier_ref);
  const [directory, setDirectory] = useState(original.project_dir);
  const [priorityText, setPriorityText] = useState(String(original.priority));
  const [seconds, setSeconds] = useState(String(original.notify_debounce_sec));
  const [temporary, setTemporary] = useState(!!original.ttl_sec);
  const [saving, setSaving] = useState(false);
  const [conflict, setConflict] = useState(false);
  const [error, setError] = useState('');
  const stale = conflict || !!batchPatch(original, batchConfig(batch));
  const form = { onFailure, setOnFailure, notifyOn, setNotifyOn, notifierRef, setNotifierRef };
  const smart = notifyOn === 'smart';
  const { channel, target, required } = notifierParts(notifierRef, notifiers);
  const parsedPriority = parseSignedInt(priorityText);
  const priorityValid = parsedPriority !== undefined;
  const patch = batchPatch(original, {
    ttl_sec: temporary ? original.ttl_sec : 0,
    project_dir: directory === original.project_dir ? directory : directory.trim(),
    priority: parsedPriority ?? original.priority,
    on_failure: onFailure ?? original.on_failure,
    notify_on: notifyOn ?? original.notify_on,
    notifier_ref: notifierRef === original.notifier_ref ? notifierRef : notifierRef.trim(),
    notify_debounce_sec: smart ? Number(seconds) : original.notify_debounce_sec,
  });
  const locked = saving || stale || !!batch.purge_pending;
  const routeChanged = patch?.notifier_ref !== undefined || patch?.notify_on !== undefined;
  const disabled = locked || !priorityValid || !patch || (routeChanged && required && !target.trim()) || (smart && seconds === '');

  async function save(event: FormEvent) {
    event.preventDefault();
    if (!patch || disabled) return;
    setSaving(true);
    setError('');
    try {
      await api.updateBatch(batch.id, patch);
      feedback.success(t.batches.configSaved);
      onClose();
      onRefresh();
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        setConflict(true);
        onRefresh();
      } else {
        setError(errMessage(err));
      }
    } finally {
      setSaving(false);
    }
  }

  return (
    <Dialog open onOpenChange={open => { if (!open && !saving) onClose(); }}>
      <DialogContent className="max-w-lg">
        <DialogHeader>
          <DialogTitle>{t.batches.configTitle}</DialogTitle>
          <DialogDescription className="font-mono">{batch.id}</DialogDescription>
          <StorageReadout scope="batch" id={batch.id} />
        </DialogHeader>
        <DialogBody>
          <form id="batch-config" onSubmit={save}>
            <fieldset disabled={locked} className="min-w-0 space-y-3">
              {!!original.ttl_sec && (
                <div className="flex items-center gap-2 border-b border-[var(--border-hairline)] pb-3 text-xs">
                  <div className="flex-1">
                    <label htmlFor="batch-retention" className="font-medium">{t.retention.keepTemporary}</label>
                    <p id="retention-description" className="mt-1 text-[11px] text-[var(--text-muted)]">
                      {temporary ? <RetentionDescription batch={batch} /> : t.retention.global}
                    </p>
                  </div>
                  <Switch id="batch-retention" aria-describedby="retention-description" checked={temporary} onCheckedChange={setTemporary} />
                </div>
              )}
              <JobPolicies form={form} notifiers={notifiers} editing />
              {!channel && notifyOn !== 'none' && (
                <p className="text-xs text-[var(--text-muted)]">{t.batches.noRoute}</p>
              )}
              {smart && (
                <div className="flex items-center justify-between gap-3">
                  <label className="text-xs text-[var(--text-secondary)]" htmlFor="batch-window">{t.settings.debounceLabel}</label>
                  <div className="flex items-center gap-2 text-xs text-[var(--text-muted)]">
                    <Input id="batch-window" className="w-20 tabular-nums" type="number" min={0} max={600}
                      required value={seconds} onChange={e => setSeconds(e.target.value)} />
                    {t.policies.secUnit}
                  </div>
                </div>
              )}
              {smart && seconds === '0' && <p className="text-xs text-[var(--text-muted)]">{t.settings.debounceTip}</p>}
              <div className="border-t border-[var(--border-hairline)] pt-3">
                <div className="flex items-center justify-between gap-3">
                  <label className="text-xs font-medium text-[var(--text-secondary)]" htmlFor="batch-priority">
                    {t.newJob.priority}
                  </label>
                  <Input
                    id="batch-priority"
                    type="text"
                    inputMode="numeric"
                    className="w-24 font-mono tabular-nums"
                    aria-describedby="batch-priority-desc"
                    value={priorityText}
                    onChange={e => setPriorityText(e.target.value)}
                  />
                </div>
                <p id="batch-priority-desc" className="mt-1.5 text-[11px] text-[var(--text-muted)]">
                  {priorityValid ? t.batches.priorityHint : (
                    <span className="text-[var(--danger-text)]">{t.newJob.priorityInvalid}</span>
                  )}
                </p>
              </div>
              <div className="border-t border-[var(--border-hairline)] pt-3">
                <FieldLabel htmlFor="batch-dir">{t.newJob.batchProjectDir}</FieldLabel>
                <Input id="batch-dir" className="font-mono" spellCheck={false} value={directory}
                  onChange={e => setDirectory(e.target.value)} placeholder="/home/user/project" />
                <p className="mt-1.5 text-[11px] text-[var(--text-muted)]">{t.batches.projectHint}</p>
              </div>
            </fieldset>
          </form>
        </DialogBody>
        <div className="space-y-2 border-t border-[var(--border-hairline)] px-4 py-3 sm:px-5">
          {batch.purge_pending ? <Alert tone="warning">{batch.purge_error || t.purge.retryNotice}</Alert>
            : stale && !saving ? <Alert tone="warning">{t.batches.configStale}</Alert>
            : error ? <Alert>{error}</Alert>
            : routeChanged && original.notifier_ref && original.notify_on !== 'none' && (
              <p className="text-xs text-[var(--text-muted)]">{t.batches.pendingNotice}</p>
            )}
          <div className="flex justify-end gap-2">
            <Button variant="outline" disabled={saving} onClick={onClose}>{locked ? t.common.close : t.common.cancel}</Button>
            {!batch.purge_pending && !stale && (
              <Button type="submit" form="batch-config" disabled={disabled}>{saving ? t.jobActions.working : t.nodes.saveChanges}</Button>
            )}
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}
