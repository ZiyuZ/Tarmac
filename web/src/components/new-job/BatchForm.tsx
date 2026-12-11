import { Plus, Trash2 } from 'lucide-react';
import type { BatchFailurePolicy, Notifier, NotifyPolicy } from '../../types';
import { useI18n } from '../../i18n';
import type { NewJobForm } from '../../hooks/useNewJobForm';
import { Button } from '../ui/button';
import { Input, Textarea } from '../ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../ui/select';
import { Switch } from '../ui/switch';
import { Tabs, TabsList, TabsTrigger } from '../ui/tabs';

interface Props {
  form: NewJobForm;
  notifiers: Notifier[];
  onClose: () => void;
}

export function BatchForm({ form, notifiers, onClose }: Props) {
  const { t } = useI18n();
  const {
    batchId, setBatchId, workDir, setWorkDir, onFailure, setOnFailure, notifyOn, setNotifyOn,
    notifierRef, setNotifierRef, batchInputMode, setBatchInputMode, batchRows, setBatchRows,
    batchJsonText, setBatchJsonText, submitting,
  } = form;
  return (
    <form onSubmit={form.handleBatchSubmit} className="space-y-4">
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
  );
}
