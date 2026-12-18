import { Plus, Trash2 } from 'lucide-react';
import type { Notifier } from '../../types';
import { useI18n } from '../../i18n';
import type { NewJobForm } from '../../hooks/useNewJobForm';
import { Button } from '../ui/button';
import { FieldLabel, Input, Textarea } from '../ui/input';
import { JobPolicies } from './JobPolicies';
import { WorkDirField } from './JobOptionsFields';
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
    batchId,
    setBatchId,
    priorityText,
    setPriorityText,
    existingBatch,
    batchInputMode,
    setBatchInputMode,
    batchRows,
    setBatchRows,
    batchJsonText,
    setBatchJsonText,
    submitting,
  } = form;
  return (
    <form onSubmit={form.handleBatchSubmit} className="space-y-4">
      {/* Batch Header Settings */}
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
        <div className="sm:col-span-2">
          <FieldLabel htmlFor="job-batch-id">{t.newJob.batchId}</FieldLabel>
          <Input
            id="job-batch-id"
            value={batchId}
            onChange={(e) => setBatchId(e.target.value)}
            placeholder={t.newJob.batchPlaceholder}
            className="font-mono"
          />
        </div>
        <div>
          <FieldLabel htmlFor="batch-priority">{t.newJob.priority}</FieldLabel>
          <Input
            id="batch-priority"
            type="text"
            inputMode="numeric"
            value={priorityText}
            onChange={(e) => setPriorityText(e.target.value)}
            aria-describedby="batch-priority-hint"
            placeholder={existingBatch ? `${t.newJob.inherit} · ${existingBatch.priority ?? 0}` : '0'}
            className="font-mono tabular-nums"
          />
          <p id="batch-priority-hint" className="mt-1 text-[11px] text-[var(--text-muted)]">
            {t.newJob.priorityHint}
          </p>
        </div>
      </div>

      <WorkDirField form={form} mode="batch" />

      <JobPolicies form={form} notifiers={notifiers} />

      {/* Job Rows vs JSON Paste */}
      <div className="border-t border-[var(--border-hairline)] pt-3">
        <div className="mb-2.5 flex flex-wrap items-center justify-between gap-2">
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
          <div className="space-y-2 sm:max-h-56 sm:overflow-y-auto sm:pr-1">
            {batchRows.map((row, idx) => (
              <div
                key={idx}
                className="flex flex-wrap items-center gap-2 rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-subtle)]/40 p-2"
              >
                <Input
                  aria-label={`${t.newJob.jobName} ${idx + 1}`}
                  value={row.name}
                  onChange={(e) => {
                    const next = [...batchRows];
                    next[idx] = { ...next[idx], name: e.target.value };
                    setBatchRows(next);
                  }}
                  placeholder={`step-${idx + 1}`}
                  className="min-w-0 flex-1 bg-[var(--bg-surface)] font-mono sm:w-28 sm:flex-none"
                />
                <Input
                  aria-label={`${t.newJob.command} ${idx + 1}`}
                  value={row.commandText}
                  onChange={(e) => {
                    const next = [...batchRows];
                    next[idx] = { ...next[idx], commandText: e.target.value };
                    setBatchRows(next);
                  }}
                  placeholder="uv run train.py --seed 1"
                  className="order-last min-w-0 basis-full bg-[var(--bg-surface)] font-mono sm:order-none sm:flex-1"
                />
                <label className="flex items-center gap-1.5 text-[11px] text-[var(--text-secondary)]">
                  GPU
                  <Input
                    type="number"
                    min={0}
                    value={row.gpus}
                    onChange={(e) => {
                      const next = [...batchRows];
                      next[idx] = { ...next[idx], gpus: Number(e.target.value) };
                      setBatchRows(next);
                    }}
                    aria-label={`${t.newJob.gpus} ${idx + 1}`}
                    className="w-14 bg-[var(--bg-surface)] px-2 tabular-nums"
                  />
                </label>
                {idx > 0 && (
                  <label className="order-last inline-flex items-center gap-1.5 sm:order-none text-[11px] text-[var(--text-secondary)] cursor-pointer">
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
                    aria-label={`${t.common.delete} ${row.name || idx + 1}`}
                    variant="ghost"
                    onClick={() => setBatchRows((prev) => prev.filter((_, i) => i !== idx))}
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
            aria-label={t.newJob.batchModeJson}
            value={batchJsonText}
            onChange={(e) => setBatchJsonText(e.target.value)}
            placeholder={t.newJob.jsonPlaceholder}
            className="font-mono"
          />
        )}
      </div>

      <div className="sticky -bottom-4 -mx-5 flex items-center justify-end gap-2 border-t border-[var(--border-hairline)] bg-[var(--bg-raised)] px-5 py-3">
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
