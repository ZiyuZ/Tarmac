import { useSystemSettings } from './useSystemSettings';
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

// Keep the original argv on submit unless the user edits the shell representation.
function commandForEditing(argv: string[]) {
  if (argv.length === 3 && argv[0] === 'bash' && argv[1] === '-lc') return argv[2];
  return argv.map(arg => /^[A-Za-z0-9_./:@+-]+$/.test(arg) ? arg : "'" + arg.replaceAll("'", "'\\''") + "'").join(' ');
}

interface Options {
  source?: Job;
  open: boolean;
  onClose: () => void;
  defaultBatchId: string;
  onCreated: (job: Job) => void;
}

export function useNewJobForm({ source, open, onClose, defaultBatchId, onCreated }: Options) {
  const { t } = useI18n();
  const [mode, setMode] = useState<'single' | 'batch'>('single');
  const [advancedOpen, setAdvancedOpen] = useState(Boolean(source));

  // Shared / Single fields
  const [name, setName] = useState(source ? source.name + '-copy' : '');
  const [batchId, setBatchId] = useState(defaultBatchId);
  const [commandText, setCommandText] = useState(() => source ? commandForEditing(source.command) : '');
  const [workDir, setWorkDir] = useState(source?.work_dir ?? '');
  const [cleanWorkspace, setCleanWorkspace] = useState(false);
  const [injectPython, setInjectPython] = useState(source?.inject_python ?? false);
  const [nodeReq, setNodeReq] = useState(source?.node_req || 'auto');
  const [gpus, setGpus] = useState(source?.gpus ?? 0);
  const [minVramMb, setMinVramMb] = useState(source?.min_vram_mb ?? 0);
  const [minDiskGb, setMinDiskGb] = useState(source?.min_disk_gb ?? 0);
  // A copied job should not inherit a queue position assigned by reordering.
  const [priority, setPriority] = useState(0);
  const [maxRetries, setMaxRetries] = useState(source?.max_retries);
  const [requireTagsText, setRequireTagsText] = useState(source?.require_tags?.join(', ') ?? '');
  const [collectGlob, setCollectGlob] = useState(source?.collect_glob ?? '');
  const [dependsOnText, setDependsOnText] = useState('');
  const [onFailure, setOnFailure] = useState<BatchFailurePolicy>();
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

  useEffect(() => {
    if (!open) return;
    setBatchId(defaultBatchId);
    setError('');
    setMaxRetries(source?.max_retries);
    setInjectPython(source?.inject_python ?? false);
    setOnFailure(undefined);
    setNotifyOn(undefined);
    setNotifierRef('');
  }, [open, defaultBatchId, source?.max_retries, source?.inject_python]);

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
        command: source && commandText === commandForEditing(source.command)
          ? source.command
          : ['bash', '-lc', trimmed],
        node: nodeReq,
        min_disk_gb: minDiskGb || undefined,
        work_dir: workDir.trim() || undefined,
        clean_workspace: cleanWorkspace || undefined,
        inject_python: injectPython || undefined,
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
          notify_debounce_sec: parsed.notify_debounce_sec,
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
    injectPython, setInjectPython,
    nodeReq, setNodeReq,
    gpus, setGpus,
    minVramMb, setMinVramMb,
    minDiskGb, setMinDiskGb,
    priority, setPriority,
    defaults,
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
