import { useState } from 'react';
import { Ban } from 'lucide-react';
import { api } from '../api';
import { interpolate, useI18n } from '../i18n';
import type { Batch } from '../types';
import { Alert } from './ui/alert';
import { Button } from './ui/button';
import { Dialog, DialogBody, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from './ui/dialog';
import { errMessage, useFeedback } from './ui/feedback';
import { Switch } from './ui/switch';

interface Props {
  batch: Batch;
  cancellable: number;
  runningOrCollecting: number;
  onClose: () => void;
  onRefresh: () => void;
}

export function BatchCancelDialog({ batch, cancellable, runningOrCollecting, onClose, onRefresh }: Props) {
  const { t } = useI18n();
  const feedback = useFeedback();
  const [archive, setArchive] = useState(false);
  const [working, setWorking] = useState(false);
  const [error, setError] = useState('');
  const canArchiveImmediately = runningOrCollecting === 0;

  async function submit() {
    if (working) return;
    setWorking(true);
    setError('');
    try {
      const res = await api.cancelBatch(batch.id, canArchiveImmediately && archive);
      if (res.errors?.length) {
        setError(res.errors.join('; '));
        onRefresh();
        return;
      }
      if (res.archived) {
        feedback.success(interpolate(t.batches.cancelBatchDoneArchived, { count: res.cancelled }));
      } else if (res.cancelling > 0) {
        feedback.success(interpolate(t.batches.cancelBatchStopping, {
          cancelled: res.cancelled,
          stopping: res.cancelling,
        }));
      } else {
        feedback.success(interpolate(t.batches.cancelBatchDone, { count: res.cancelled }));
      }
      onClose();
      onRefresh();
    } catch (err) {
      setError(errMessage(err));
    } finally {
      setWorking(false);
    }
  }

  return (
    <Dialog open onOpenChange={(open) => { if (!open && !working) onClose(); }}>
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2">
            <Ban className="h-4 w-4 text-[var(--danger-text)]" />
            {t.batches.cancelBatchTitle}
          </DialogTitle>
          <DialogDescription className="font-mono">{batch.id}</DialogDescription>
        </DialogHeader>
        <DialogBody className="space-y-3 text-xs">
          <p className="text-[var(--text-secondary)]">
            {interpolate(t.batches.cancelBatchDesc, { count: cancellable })}
          </p>
          {runningOrCollecting > 0 ? (
            <Alert tone="warning">
              {interpolate(t.batches.cancelBatchRunningNote, { count: runningOrCollecting })}
            </Alert>
          ) : (
            <div className="flex items-center gap-3 rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-subtle)]/50 px-3 py-2.5">
              <div className="flex-1">
                <label htmlFor="cancel-batch-archive" className="font-medium text-[var(--text-primary)]">
                  {t.batches.cancelBatchArchive}
                </label>
                <p id="cancel-batch-archive-hint" className="mt-0.5 text-[11px] text-[var(--text-muted)]">
                  {t.batches.cancelBatchArchiveHint}
                </p>
              </div>
              <Switch
                id="cancel-batch-archive"
                aria-describedby="cancel-batch-archive-hint"
                checked={archive}
                disabled={working}
                onCheckedChange={setArchive}
              />
            </div>
          )}
          {error && <Alert tone="danger">{error}</Alert>}
        </DialogBody>
        <DialogFooter>
          <Button variant="outline" disabled={working} onClick={onClose}>
            {t.common.cancel}
          </Button>
          <Button variant="destructive" disabled={working} onClick={submit}>
            {working
              ? t.jobActions.working
              : canArchiveImmediately && archive
                ? t.batches.cancelBatchConfirmArchive
                : t.batches.cancelBatchConfirm}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
