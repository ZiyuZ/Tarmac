import { useNewJobForm } from '../hooks/useNewJobForm';
import { useI18n } from '../i18n';
import type { Job, Node, Notifier } from '../types';
import { Dialog, DialogBody, DialogContent, DialogDescription, DialogHeader, DialogTitle } from './ui/dialog';
import { Tabs, TabsList, TabsTrigger } from './ui/tabs';
import { Alert } from './ui/alert';
import { BatchForm } from './new-job/BatchForm';
import { SingleJobForm } from './new-job/SingleJobForm';

interface NewJobModalProps {
  open: boolean;
  onClose: () => void;
  nodes: Node[];
  notifiers: Notifier[];
  defaultBatchId?: string;
  onCreated: (job: Job) => void;
}

export function NewJobModal({
  open,
  onClose,
  nodes,
  notifiers,
  defaultBatchId = '',
  onCreated,
}: NewJobModalProps) {
  const { t } = useI18n();
  const form = useNewJobForm({ open, onClose, defaultBatchId, onCreated });
  const { mode, setMode, error } = form;

  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-w-2xl">
        <DialogHeader>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <DialogTitle>{t.newJob.title}</DialogTitle>
              <DialogDescription>{t.newJob.subtitle}</DialogDescription>
            </div>
            <Tabs value={mode} onValueChange={(v) => setMode(v as 'single' | 'batch')}>
              <TabsList>
                <TabsTrigger value="single">{t.newJob.tabSingle}</TabsTrigger>
                <TabsTrigger value="batch">{t.newJob.tabBatch}</TabsTrigger>
              </TabsList>
            </Tabs>
          </div>
        </DialogHeader>

        <DialogBody>
          {error && (
            <Alert tone="danger" className="mb-4">
              {error}
            </Alert>
          )}

          {mode === 'single' ? (
            <SingleJobForm form={form} nodes={nodes} notifiers={notifiers} onClose={onClose} />
          ) : (
            <BatchForm form={form} notifiers={notifiers} onClose={onClose} />
          )}
        </DialogBody>
      </DialogContent>
    </Dialog>
  );
}
