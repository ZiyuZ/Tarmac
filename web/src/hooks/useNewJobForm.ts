import { useEffect, useState, type FormEvent } from 'react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type {
  BatchFailurePolicy,
  CreateJobRequest,
  Job,
  NotifyPolicy,
  SubmitBatchRequest,
} from '../types';

export interface BatchJobRow {
  name: string;
  commandText: string;
  gpus: number;
  dependsPrev: boolean;
}

interface Options {
  open: boolean;
  onClose: () => void;
  defaultBatchId: string;
  onCreated: (job: Job) => void;
}

export function useNewJobForm({ open, onClose, defaultBatchId, onCreated }: Options) {
  const { t } = useI18n();
  const [mode, setMode] = useState<'single' | 'batch'>('single');
  const [advancedOpen, setAdvancedOpen] = useState(false);

  // Shared / Single fields
  const [name, setName] = useState('');
  const [batchId, setBatchId] = useState(defaultBatchId);
  const [commandText, setCommandText] = useState('');
  const [workDir, setWorkDir] = useState('');
  const [cleanWorkspace, setCleanWorkspace] = useState(false);
  const [nodeReq, setNodeReq] = useState('auto');
  const [gpus, setGpus] = useState(0);
  const [minVramMb, setMinVramMb] = useState(0);
  const [priority, setPriority] = useState(0);
  const [maxRetries, setMaxRetries] = useState(1);
  const [requireTagsText, setRequireTagsText] = useState('');
  const [collectGlob, setCollectGlob] = useState('');
  const [dependsOnText, setDependsOnText] = useState('');
  const [onFailure, setOnFailure] = useState<BatchFailurePolicy>('continue');
  const [notifyOn, setNotifyOn] = useState<NotifyPolicy>('smart');
  const [notifierRef, setNotifierRef] = useState('');

  // Batch fields
  const [batchInputMode, setBatchInputMode] = useState<'rows' | 'json'>('rows');
  const [batchRows, setBatchRows] = useState<BatchJobRow[]>([
    { name: 'step-1', commandText: '', gpus: 0, dependsPrev: false },
    { name: 'step-2', commandText: '', gpus: 0, dependsPrev: true },
  ]);
  const [batchJsonText, setBatchJsonText] = useState('');

  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState('');

  useEffect(() => {
    if (open) {
      setBatchId(defaultBatchId);
      setError('');
    }
  }, [open, defaultBatchId]);

  const handleSingleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError('');
    const trimmed = commandText.trim();
    if (!trimmed) {
      setError(t.newJob.commandRequired);
      return;
    }

    const require_tags = requireTagsText
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);

    const depends_on = dependsOnText
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean);

    setSubmitting(true);
    try {
      const created = await api.createJob({
        name: name.trim() || undefined,
        batch_id: batchId.trim() || undefined,
        command: ['bash', '-lc', trimmed],
        work_dir: workDir.trim() || undefined,
        clean_workspace: cleanWorkspace || undefined,
        project_dir: workDir.trim() || undefined,
        require_tags: require_tags.length > 0 ? require_tags : undefined,
        gpus,
        min_vram_mb: minVramMb > 0 ? minVramMb : undefined,
        priority,
        max_retries: maxRetries,
        collect_glob: collectGlob.trim() || undefined,
        depends_on: depends_on.length > 0 ? depends_on : undefined,
        on_failure: onFailure,
        notify_on: notifyOn,
        notifier_ref: notifierRef.trim() || undefined,
      });
      onCreated(created);
      onClose();
      setName('');
      setCommandText('');
      setDependsOnText('');
    } catch (err) {
      setError(err instanceof Error ? err.message : t.newJob.submitError);
    } finally {
      setSubmitting(false);
    }
  };

  const handleBatchSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError('');

    let payload: SubmitBatchRequest;
    if (batchInputMode === 'json') {
      try {
        const parsed = JSON.parse(batchJsonText) as SubmitBatchRequest;
        if (!parsed || !Array.isArray(parsed.jobs) || parsed.jobs.length === 0) {
          setError(t.newJob.jobsRequired);
          return;
        }
        payload = {
          batch_id: parsed.batch_id ?? (batchId.trim() || undefined),
          project_dir: parsed.project_dir ?? (workDir.trim() || undefined),
          on_failure: parsed.on_failure ?? onFailure,
          notify_on: parsed.notify_on ?? notifyOn,
          notifier_ref: parsed.notifier_ref ?? (notifierRef.trim() || undefined),
          jobs: parsed.jobs,
        };
      } catch {
        setError(t.newJob.invalidJson);
        return;
      }
    } else {
      const validRows = batchRows.filter((r) => r.commandText.trim() !== '');
      if (validRows.length === 0) {
        setError(t.newJob.jobsRequired);
        return;
      }
      const jobs: CreateJobRequest[] = validRows.map((row, idx) => {
        const jobName = row.name.trim() || `job-${idx + 1}`;
        const prevName = idx > 0 ? validRows[idx - 1].name.trim() || `job-${idx}` : undefined;
        return {
          name: jobName,
          command: ['bash', '-lc', row.commandText.trim()],
          gpus: row.gpus,
          depends_on: row.dependsPrev && prevName ? [prevName] : undefined,
        };
      });
      payload = {
        batch_id: batchId.trim() || undefined,
        project_dir: workDir.trim() || undefined,
        on_failure: onFailure,
        notify_on: notifyOn,
        notifier_ref: notifierRef.trim() || undefined,
        jobs,
      };
    }

    setSubmitting(true);
    try {
      const res = await api.submitBatch(payload);
      if (res.jobs && res.jobs.length > 0) {
        onCreated(res.jobs[0]);
      }
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : t.newJob.submitError);
    } finally {
      setSubmitting(false);
    }
  };

  return {
    mode, setMode,
    advancedOpen, setAdvancedOpen,
    name, setName,
    batchId, setBatchId,
    commandText, setCommandText,
    workDir, setWorkDir,
    cleanWorkspace, setCleanWorkspace,
    nodeReq, setNodeReq,
    gpus, setGpus,
    minVramMb, setMinVramMb,
    priority, setPriority,
    maxRetries, setMaxRetries,
    requireTagsText, setRequireTagsText,
    collectGlob, setCollectGlob,
    dependsOnText, setDependsOnText,
    onFailure, setOnFailure,
    notifyOn, setNotifyOn,
    notifierRef, setNotifierRef,
    batchInputMode, setBatchInputMode,
    batchRows, setBatchRows,
    batchJsonText, setBatchJsonText,
    submitting,
    error,
    handleSingleSubmit,
    handleBatchSubmit,
  };
}

export type NewJobForm = ReturnType<typeof useNewJobForm>;
