import { formatCommand, jobCreateOptions, scriptIndex } from '../jobConfig';
import { parseSignedInt } from '../batchConfig';
import { useJobFields } from './useJobFields';
import { useSystemSettings } from './useSystemSettings';
import { useState, type FormEvent } from 'react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type {
  Batch,
  BatchFailurePolicy,
  Job,
  JobSubmission,
  NotifyPolicy,
  SubmitBatchRequest,
} from '../types';

export interface BatchJobRow {
  name: string;
  commandText: string;
  gpus: number;
  dependsPrev: boolean;
}

// Keep the original argv on submit unless the user edits the shell representation.
function commandForEditing(argv: string[]) {
  const index = scriptIndex(argv);
  return index < 0 ? formatCommand(argv) : argv[index];
}

interface Options {
  source?: Job;
  batches: Batch[];
  onClose: () => void;
  defaultBatchId: string;
  onCreated: (job: Job) => void;
}

export function useNewJobForm({ source, onClose, batches, defaultBatchId, onCreated }: Options) {
  const { t } = useI18n();
  const [mode, setMode] = useState<'single' | 'batch'>('single');
  const [advancedOpen, setAdvancedOpen] = useState(Boolean(source));

  // Shared / Single fields
  const [name, setName] = useState(source ? source.name + '-copy' : '');
  const [batchId, setBatchId] = useState(defaultBatchId);
  const [commandText, setCommandText] = useState(() => source ? commandForEditing(source.command) : '');
  const fields = useJobFields(source);
  const { workDir, options } = fields;
  // A copied job should not inherit a queue position assigned by reordering.
  const [priorityText, setPriorityText] = useState('');
  const [maxRetries, setMaxRetries] = useState(source?.max_retries);
  const [onFailure, setOnFailure] = useState<BatchFailurePolicy>();
  const [ttl, setTTL] = useState(0);
  const existingBatch = batches.find(b => b.id === batchId.trim());
  const ttlSec = existingBatch ? undefined : ttl || undefined;
  const [notifyOn, setNotifyOn] = useState<NotifyPolicy>();
  const { settings: defaults } = useSystemSettings();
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

  const handleSingleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError('');
    const trimmed = commandText.trim();
    if (!trimmed) {
      setError(t.newJob.commandRequired);
      return;
    }

    if (!fields.validEnv) {
      setAdvancedOpen(true);
      return;
    }

    const parsedPriority = priorityText.trim() === '' ? undefined : parseSignedInt(priorityText);
    if (priorityText.trim() !== '' && parsedPriority === undefined) {
      setError(t.newJob.priorityInvalid);
      setAdvancedOpen(true);
      return;
    }

    setSubmitting(true);
    try {
      const created = await api.createJob({
        ttl_sec: ttlSec,
        name: name.trim() || undefined,
        batch_id: batchId.trim() || undefined,
        command: source && commandText === commandForEditing(source.command)
          ? source.command
          : ['bash', '-lc', trimmed],
        ...jobCreateOptions(options),
        priority: parsedPriority,
        max_retries: maxRetries,
        on_failure: onFailure,
        notify_on: notifyOn,
        notifier_ref: notifierRef.trim() || undefined,
      });
      onCreated(created);
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : t.newJob.submitError);
    } finally {
      setSubmitting(false);
    }
  };

  const handleBatchSubmit = async (e: FormEvent) => {
    e.preventDefault();
    setError('');

    const parsedPriority = priorityText.trim() === '' ? undefined : parseSignedInt(priorityText);
    if (priorityText.trim() !== '' && parsedPriority === undefined) {
      setError(t.newJob.priorityInvalid);
      return;
    }

    let payload: SubmitBatchRequest;
    if (batchInputMode === 'json') {
      try {
        const parsed = JSON.parse(batchJsonText) as SubmitBatchRequest;
        if (!parsed || !Array.isArray(parsed.jobs) || parsed.jobs.length === 0) {
          setError(t.newJob.jobsRequired);
          return;
        }
        if (ttlSec && parsed.ttl_sec !== undefined && parsed.ttl_sec !== ttlSec) {
          setError(t.retention.conflict);
          return;
        }
        payload = {
          ...parsed,
          ttl_sec: parsed.ttl_sec ?? ttlSec,
          batch_id: parsed.batch_id ?? (batchId.trim() || undefined),
          project_dir: parsed.project_dir ?? (workDir.trim() || undefined),
          priority: parsed.priority ?? parsedPriority,
          on_failure: parsed.on_failure ?? onFailure,
          notify_on: parsed.notify_on ?? notifyOn,
          notifier_ref: parsed.notifier_ref ?? (notifierRef.trim() || undefined),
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
      const jobs: JobSubmission[] = validRows.map((row, idx) => {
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
        ttl_sec: ttlSec,
        batch_id: batchId.trim() || undefined,
        project_dir: workDir.trim() || undefined,
        priority: parsedPriority,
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
    ...fields,
    priorityText, setPriorityText,
    defaults,
    maxRetries, setMaxRetries,
    ttl, setTTL, existingBatch,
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
