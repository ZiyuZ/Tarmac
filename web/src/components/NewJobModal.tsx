import { useEffect, useState, type FormEvent } from 'react';
import { ChevronDown, ChevronRight, Plus, Trash2 } from 'lucide-react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type {
  BatchFailurePolicy,
  CreateJobRequest,
  Job,
  Node,
  Notifier,
  NotifyPolicy,
  SubmitBatchRequest,
} from '../types';
import { Button } from './ui/button';
import {
  Dialog,
  DialogBody,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from './ui/dialog';
import { Input, Textarea } from './ui/input';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from './ui/select';
import { Switch } from './ui/switch';
import { Tabs, TabsList, TabsTrigger } from './ui/tabs';
import { Alert } from './ui/alert';

interface NewJobModalProps {
  open: boolean;
  onClose: () => void;
  nodes: Node[];
  notifiers: Notifier[];
  defaultBatchId?: string;
  onCreated: (job: Job) => void;
}

interface BatchJobRow {
  name: string;
  commandText: string;
  gpus: number;
  dependsPrev: boolean;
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
            <form onSubmit={handleSingleSubmit} className="space-y-4">
              {/* Core Section */}
              <div className="space-y-3">
                <div className="text-[11px] font-semibold uppercase tracking-wider text-[var(--text-muted)]">
                  {t.newJob.sectionCore}
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                    {t.newJob.command} <span className="text-[var(--danger-text)]">*</span>
                  </label>
                  <Textarea
                    rows={2}
                    value={commandText}
                    onChange={(e) => setCommandText(e.target.value)}
                    placeholder="uv run python train.py --epochs 50 --lr 3e-4"
                    className="font-mono"
                  />
                  <p className="mt-1 text-[11px] text-[var(--text-muted)]">
                    {t.newJob.commandHint}
                  </p>
                </div>

                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                  <div>
                    <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                      {t.newJob.jobName}
                    </label>
                    <Input
                      value={name}
                      onChange={(e) => setName(e.target.value)}
                      placeholder="exp-v1-baseline"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                      {t.newJob.batchId}
                    </label>
                    <Input
                      value={batchId}
                      onChange={(e) => setBatchId(e.target.value)}
                      placeholder={t.newJob.batchPlaceholder}
                      className="font-mono"
                    />
                  </div>
                </div>
              </div>

              {/* Target Section */}
              <div className="space-y-3 border-t border-[var(--border-hairline)] pt-3">
                <div className="text-[11px] font-semibold uppercase tracking-wider text-[var(--text-muted)]">
                  {t.newJob.sectionTarget}
                </div>
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                  <div>
                    <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                      {t.newJob.targetNode}
                    </label>
                    <Select value={nodeReq} onValueChange={setNodeReq}>
                      <SelectTrigger>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="auto">{t.newJob.autoNode}</SelectItem>
                        {nodes.map((n) => (
                          <SelectItem key={n.id} value={n.id}>
                            {n.id} ({n.kind})
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </div>
                  <div>
                    <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                      {t.newJob.gpus}
                    </label>
                    <Input
                      type="number"
                      min={0}
                      max={16}
                      value={gpus}
                      onChange={(e) => setGpus(Number(e.target.value))}
                      className="tabular-nums"
                    />
                  </div>
                  <div>
                    <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                      {t.newJob.workDir}
                    </label>
                    <Input
                      value={workDir}
                      onChange={(e) => setWorkDir(e.target.value)}
                      placeholder={t.newJob.workDirPlaceholder}
                      className="font-mono"
                    />
                  </div>
                </div>
              </div>

              {/* Collapsible Advanced */}
              <div className="border-t border-[var(--border-hairline)] pt-3">
                <button
                  type="button"
                  onClick={() => setAdvancedOpen((v) => !v)}
                  className="flex items-center gap-1.5 text-xs font-medium text-[var(--text-secondary)] hover:text-[var(--text-primary)] cursor-pointer"
                >
                  {advancedOpen ? (
                    <ChevronDown className="h-3.5 w-3.5" />
                  ) : (
                    <ChevronRight className="h-3.5 w-3.5" />
                  )}
                  {t.newJob.sectionAdvanced}
                </button>

                {advancedOpen && (
                  <div className="mt-3 space-y-3">
                    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                      <div>
                        <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                          {t.newJob.dependsOn}
                        </label>
                        <Input
                          value={dependsOnText}
                          onChange={(e) => setDependsOnText(e.target.value)}
                          placeholder="prep-data, j-a1b2c3"
                          className="font-mono"
                        />
                      </div>
                      <div>
                        <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                          {t.newJob.collectGlob}
                        </label>
                        <Input
                          value={collectGlob}
                          onChange={(e) => setCollectGlob(e.target.value)}
                          placeholder="*.json,*.png"
                          className="font-mono"
                        />
                      </div>
                    </div>

                    <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
                      <div>
                        <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                          {t.newJob.minVram}
                        </label>
                        <Input
                          type="number"
                          min={0}
                          step={1024}
                          value={minVramMb}
                          onChange={(e) => setMinVramMb(Number(e.target.value))}
                          className="tabular-nums"
                        />
                      </div>
                      <div>
                        <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                          {t.newJob.priority}
                        </label>
                        <Input
                          type="number"
                          value={priority}
                          onChange={(e) => setPriority(Number(e.target.value))}
                          className="tabular-nums"
                        />
                      </div>
                      <div>
                        <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                          {t.newJob.maxRetries}
                        </label>
                        <Input
                          type="number"
                          min={0}
                          max={10}
                          value={maxRetries}
                          onChange={(e) => setMaxRetries(Number(e.target.value))}
                          className="tabular-nums"
                        />
                      </div>
                      <div>
                        <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                          {t.newJob.requireTags}
                        </label>
                        <Input
                          value={requireTagsText}
                          onChange={(e) => setRequireTagsText(e.target.value)}
                          placeholder="4090, nvme"
                        />
                      </div>
                    </div>

                    <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                      <div>
                        <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                          {t.newJob.onFailure}
                        </label>
                        <Select
                          value={onFailure}
                          onValueChange={(v) => setOnFailure(v as BatchFailurePolicy)}
                        >
                          <SelectTrigger>
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            <SelectItem value="continue">{t.policies.continue}</SelectItem>
                            <SelectItem value="stop_batch">{t.policies.stop_batch}</SelectItem>
                          </SelectContent>
                        </Select>
                      </div>
                      <div>
                        <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                          {t.newJob.notifyPolicy}
                        </label>
                        <Select
                          value={notifyOn}
                          onValueChange={(v) => setNotifyOn(v as NotifyPolicy)}
                        >
                          <SelectTrigger>
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            <SelectItem value="smart">{t.policies.smart}</SelectItem>
                            <SelectItem value="batch_only">{t.policies.batch_only}</SelectItem>
                            <SelectItem value="every_job">{t.policies.every_job}</SelectItem>
                            <SelectItem value="failure_only">{t.policies.failure_only}</SelectItem>
                            <SelectItem value="none">{t.policies.none}</SelectItem>
                          </SelectContent>
                        </Select>
                      </div>
                      <div>
                        <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                          {t.newJob.notifierPreset}
                        </label>
                        <Input
                          list="tarmac-notifiers-list"
                          value={notifierRef}
                          onChange={(e) => setNotifierRef(e.target.value)}
                          placeholder={t.newJob.notifierPlaceholder}
                        />
                        <datalist id="tarmac-notifiers-list">
                          {notifiers.map((n) => (
                            <option key={n.name} value={n.name} />
                          ))}
                        </datalist>
                      </div>
                    </div>
                    <label className="flex cursor-pointer items-center gap-2 text-xs text-[var(--text-secondary)]">
                      <input
                        type="checkbox"
                        checked={cleanWorkspace}
                        onChange={(e) => setCleanWorkspace(e.target.checked)}
                        className="h-3.5 w-3.5 rounded border-[var(--border-default)] accent-[var(--accent)]"
                      />
                      <span>{t.newJob.cleanWorkspace}</span>
                    </label>
                  </div>
                )}
              </div>
              <div className="flex items-center justify-end gap-2 border-t border-[var(--border-hairline)] pt-3">
                <Button type="button" variant="outline" onClick={onClose}>
                  {t.newJob.cancel}
                </Button>
                <Button type="submit" disabled={submitting}>
                  {submitting ? t.newJob.submitting : t.newJob.submit}
                </Button>
              </div>
            </form>
          ) : (
            <form onSubmit={handleBatchSubmit} className="space-y-4">
              {/* Batch Header Settings */}
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div>
                  <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                    {t.newJob.batchId}
                  </label>
                  <Input
                    value={batchId}
                    onChange={(e) => setBatchId(e.target.value)}
                    placeholder={t.newJob.batchPlaceholder}
                    className="font-mono"
                  />
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                    {t.newJob.batchProjectDir}
                  </label>
                  <Input
                    value={workDir}
                    onChange={(e) => setWorkDir(e.target.value)}
                    placeholder={t.newJob.workDirPlaceholder}
                    className="font-mono"
                  />
                </div>
              </div>

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                <div>
                  <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                    {t.newJob.onFailure}
                  </label>
                  <Select
                    value={onFailure}
                    onValueChange={(v) => setOnFailure(v as BatchFailurePolicy)}
                  >
                    <SelectTrigger>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="continue">{t.policies.continue}</SelectItem>
                      <SelectItem value="stop_batch">{t.policies.stop_batch}</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                    {t.newJob.notifyPolicy}
                  </label>
                  <Select
                    value={notifyOn}
                    onValueChange={(v) => setNotifyOn(v as NotifyPolicy)}
                  >
                    <SelectTrigger>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="smart">{t.policies.smart}</SelectItem>
                      <SelectItem value="batch_only">{t.policies.batch_only}</SelectItem>
                      <SelectItem value="every_job">{t.policies.every_job}</SelectItem>
                      <SelectItem value="failure_only">{t.policies.failure_only}</SelectItem>
                      <SelectItem value="none">{t.policies.none}</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <div>
                  <label className="mb-1 block text-xs font-medium text-[var(--text-secondary)]">
                    {t.newJob.notifierPreset}
                  </label>
                  <Input
                    list="tarmac-notifiers-list-batch"
                    value={notifierRef}
                    onChange={(e) => setNotifierRef(e.target.value)}
                    placeholder={t.newJob.notifierPlaceholder}
                  />
                  <datalist id="tarmac-notifiers-list-batch">
                    {notifiers.map((n) => (
                      <option key={n.name} value={n.name} />
                    ))}
                  </datalist>
                </div>
              </div>

              {/* Job Rows vs JSON Paste */}
              <div className="border-t border-[var(--border-hairline)] pt-3">
                <div className="mb-2.5 flex items-center justify-between">
                  <Tabs
                    value={batchInputMode}
                    onValueChange={(v) => setBatchInputMode(v as 'rows' | 'json')}
                  >
                    <TabsList>
                      <TabsTrigger value="rows">{t.newJob.batchModeRows}</TabsTrigger>
                      <TabsTrigger value="json">{t.newJob.batchModeJson}</TabsTrigger>
                    </TabsList>
                  </Tabs>
                  {batchInputMode === 'rows' && (
                    <Button
                      type="button"
                      size="xs"
                      variant="outline"
                      onClick={() =>
                        setBatchRows((prev) => [
                          ...prev,
                          {
                            name: `step-${prev.length + 1}`,
                            commandText: '',
                            gpus: 0,
                            dependsPrev: true,
                          },
                        ])
                      }
                    >
                      <Plus className="h-3 w-3" />
                      {t.newJob.addRow}
                    </Button>
                  )}
                </div>

                {batchInputMode === 'rows' ? (
                  <div className="max-h-56 space-y-2 overflow-y-auto pr-1">
                    {batchRows.map((row, idx) => (
                      <div
                        key={idx}
                        className="flex flex-wrap items-center gap-2 rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-subtle)]/40 p-2"
                      >
                        <Input
                          value={row.name}
                          onChange={(e) => {
                            const next = [...batchRows];
                            next[idx] = { ...next[idx], name: e.target.value };
                            setBatchRows(next);
                          }}
                          placeholder={`step-${idx + 1}`}
                          className="w-28 bg-[var(--bg-surface)] font-mono"
                        />
                        <Input
                          value={row.commandText}
                          onChange={(e) => {
                            const next = [...batchRows];
                            next[idx] = { ...next[idx], commandText: e.target.value };
                            setBatchRows(next);
                          }}
                          placeholder="python train.py --seed 1"
                          className="min-w-[180px] flex-1 bg-[var(--bg-surface)] font-mono"
                        />
                        <Input
                          type="number"
                          min={0}
                          max={16}
                          value={row.gpus}
                          onChange={(e) => {
                            const next = [...batchRows];
                            next[idx] = { ...next[idx], gpus: Number(e.target.value) };
                            setBatchRows(next);
                          }}
                          aria-label={t.newJob.gpus}
                          className="w-16 bg-[var(--bg-surface)] tabular-nums"
                        />
                        {idx > 0 && (
                          <label className="inline-flex items-center gap-1.5 text-[11px] text-[var(--text-secondary)] cursor-pointer">
                            <Switch
                              checked={row.dependsPrev}
                              onCheckedChange={(checked) => {
                                const next = [...batchRows];
                                next[idx] = { ...next[idx], dependsPrev: checked };
                                setBatchRows(next);
                              }}
                            />
                            <span>{t.newJob.dependsPrev}</span>
                          </label>
                        )}
                        {batchRows.length > 1 && (
                          <Button
                            type="button"
                            size="icon-sm"
                            aria-label={t.common.delete}
                            variant="ghost"
                            onClick={() =>
                              setBatchRows((prev) => prev.filter((_, i) => i !== idx))
                            }
                            className="hover:text-[var(--danger-text)]"
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </Button>
                        )}
                      </div>
                    ))}
                  </div>
                ) : (
                  <Textarea
                    rows={7}
                    value={batchJsonText}
                    onChange={(e) => setBatchJsonText(e.target.value)}
                    placeholder={t.newJob.jsonPlaceholder}
                    className="font-mono"
                  />
                )}
              </div>

              <div className="flex items-center justify-end gap-2 border-t border-[var(--border-hairline)] pt-3">
                <Button type="button" variant="outline" onClick={onClose}>
                  {t.newJob.cancel}
                </Button>
                <Button type="submit" disabled={submitting}>
                  {submitting ? t.newJob.submitting : t.newJob.submitBatch}
                </Button>
              </div>
            </form>
          )}
        </DialogBody>
      </DialogContent>
    </Dialog>
  );
}
