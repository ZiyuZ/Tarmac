import { useState, type FormEvent } from 'react';
import { api, ApiError } from '../../api';
import { useJobRequirements } from '../../hooks/useJobRequirements';
import { interpolate, useI18n } from '../../i18n';
import { editConflict, environmentValid, jobPatch, scriptIndex } from '../../jobConfig';
import type { Job, Node } from '../../types';
import { EnvPairsEditor } from '../EnvPairsEditor';
import { LimitFields, RetryField, TagsField, TargetFields } from '../new-job/RequirementFields';
import { Alert } from '../ui/alert';
import { Button } from '../ui/button';
import { Dialog, DialogBody, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '../ui/dialog';
import { errMessage, useFeedback } from '../ui/feedback';
import { CommandEditor } from './CommandEditor';

interface Props {
  job: Job;
  nodes: Node[];
  onClose: () => void;
  onRefresh: () => void;
}

export function EditJobDialog({ job, nodes, onClose, onRefresh }: Props) {
  const { t } = useI18n();
  const c = t.jobConfig;
  const feedback = useFeedback();
  // A live update must never move the version check forward underneath a draft.
  const [original] = useState(job);
  const [maxRetries, setMaxRetries] = useState<number | undefined>(original.max_retries);
  const [command, setCommand] = useState(original.command);
  const [env, setEnv] = useState(() => Object.entries(original.env ?? {}).map(([key, value]) => ({ key, value })));
  const [shellConfirmed, setShellConfirmed] = useState(false);
  const [saving, setSaving] = useState(false);
  const [conflict, setConflict] = useState(false);
  const [error, setError] = useState('');
  const form = useJobRequirements(original);
  const script = scriptIndex(original.command);
  const switchToShell = script < 0 && command.length === 1;
  const validEnv = environmentValid(env);
  const validCommand = !!command[Math.max(0, script)]?.trim() && !command.some(arg => arg.includes('\0'));
  const stale = conflict || editConflict(original, job);
  const tags = original.require_tags ?? [];
  const patch = jobPatch(original, {
    command,
    env: Object.fromEntries(env.map(({ key, value }) => [key, value])),
    node: form.nodeReq,
    gpus: form.gpus,
    max_retries: maxRetries ?? original.max_retries,
    min_vram_mb: form.minVramMb,
    min_disk_gb: form.minDiskGb,
    require_tags: form.requireTagsText === tags.join(', ') ? tags
      : form.requireTagsText.split(',').map(tag => tag.trim()).filter(Boolean),
  });
  const disabled = maxRetries === undefined || !patch || stale || saving || !validCommand || !validEnv || (switchToShell && !shellConfirmed);

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (disabled || !patch) return;
    setSaving(true);
    setError('');
    try {
      await api.updateJob(original.id, patch);
      feedback.success(original.status === 'failed' ? c.savedFailed : c.saved);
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
      <DialogContent className="max-w-2xl">
        <DialogHeader>
          <DialogTitle>{c.edit}</DialogTitle>
          <DialogDescription>{original.name} · {interpolate(c.revision, { n: original.config_revision })}</DialogDescription>
        </DialogHeader>
        <DialogBody>
          <form id="edit-job" onSubmit={submit}>
            <fieldset className="min-w-0 space-y-4" disabled={saving || stale}>
              <CommandEditor command={command} script={script} onChange={value => {
                setCommand(value);
                setShellConfirmed(false);
              }} />
              {!validCommand && <Alert>{t.newJob.commandRequired}</Alert>}
              {switchToShell && (
                <Alert tone="warning">
                  <label className="flex items-start gap-2">
                    <input type="checkbox" checked={shellConfirmed} onChange={e => setShellConfirmed(e.target.checked)} />
                    {c.confirmShell}
                  </label>
                </Alert>
              )}
              <div className="grid grid-cols-2 gap-3 border-y border-[var(--border-hairline)] py-3 sm:grid-cols-[minmax(0,1.6fr)_5rem_minmax(0,1fr)_minmax(0,1fr)]">
                <TargetFields form={form} nodes={nodes} />
                <LimitFields form={form} />
                <div className="col-span-full grid grid-cols-[minmax(0,1fr)_7rem] gap-3 sm:grid-cols-[minmax(0,1fr)_9rem]">
                  <div><TagsField form={form} /></div>
                  <RetryField value={maxRetries} onChange={setMaxRetries} />
                </div>
              </div>
              <EnvPairsEditor envPairs={env} setEnvPairs={setEnv} maskValues />
              {!validEnv && <Alert>{c.envInvalid}</Alert>}
            </fieldset>
          </form>
        </DialogBody>
        <div className="space-y-2 border-t border-[var(--border-hairline)] px-4 py-3 sm:px-5">
          {stale && !saving ? <Alert tone="warning">{c.stale}</Alert> : error && <Alert>{error}</Alert>}
          <div className="flex justify-end gap-2">
            <Button variant="outline" disabled={saving} onClick={onClose}>{stale ? t.common.close : t.common.cancel}</Button>
            {!stale && (
              <Button type="submit" form="edit-job" disabled={disabled}>{saving ? t.jobActions.working : t.nodes.saveChanges}</Button>
            )}
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}
