import { useNewJobForm } from '../hooks/useNewJobForm';
import { useI18n } from '../i18n';
import type { Batch, Job, Node, Notifier } from '../types';
import {
  Dialog,
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from './ui/dialog';
import { Tabs, TabsList, TabsTrigger } from './ui/tabs';
import { Alert } from './ui/alert';
import { BatchForm } from './new-job/BatchForm';
import { SingleJobForm } from './new-job/SingleJobForm';

interface NewJobModalProps {
  open: boolean;
  onClose: () => void;
  nodes: Node[];
  batches: Batch[];
  notifiers: Notifier[];
  defaultBatchId?: string;
  source?: Job;
  onCreated: (job: Job) => void;
}

export function NewJobModal({ open, ...props }: NewJobModalProps) {
  return (
    <Dialog open={open} onOpenChange={(o) => !o && props.onClose()}>
      <DialogContent className="max-w-2xl">
        <NewJobContent {...props} />
      </DialogContent>
    </Dialog>
  );
}

// Mount the draft with the dialog so reopening for a different batch cannot
// pick up an old work directory, environment or cleanup request.
function NewJobContent({
  onClose,
  nodes,
  notifiers,
  batches,
  defaultBatchId = '',
  source,
  onCreated,
}: Omit<NewJobModalProps, 'open'>) {
  const { t } = useI18n();
  const form = useNewJobForm({ source, onClose, batches, defaultBatchId, onCreated });
  const { mode, setMode, error } = form;

  return (
    <>
      <DialogHeader>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <DialogTitle>{source ? t.jobActions.copy : t.newJob.title}</DialogTitle>
            <DialogDescription className={source ? undefined : 'sr-only'}>
              {source ? t.jobActions.copyHint : t.newJob.subtitle}
            </DialogDescription>
          </div>
          {!source && (
            <Tabs value={mode} onValueChange={(v) => setMode(v as 'single' | 'batch')}>
              <TabsList>
                <TabsTrigger value="single">{t.newJob.tabSingle}</TabsTrigger>
                <TabsTrigger value="batch">{t.newJob.tabBatch}</TabsTrigger>
              </TabsList>
            </Tabs>
          )}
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
    </>
  );
}
