import { ChevronDown, ChevronRight } from 'lucide-react';
import type { Node, Notifier } from '../../types';
import { useI18n } from '../../i18n';
import type { NewJobForm } from '../../hooks/useNewJobForm';
import { Button } from '../ui/button';
import { FieldLabel, Input, Textarea } from '../ui/input';
import { TargetFields } from './RequirementFields';
import { AdvancedOptions } from './AdvancedOptions';
import { WorkDirField } from './JobOptionsFields';

interface Props {
  form: NewJobForm;
  nodes: Node[];
  notifiers: Notifier[];
  onClose: () => void;
}

export function SingleJobForm({ form, nodes, notifiers, onClose }: Props) {
  const { t } = useI18n();
  const {
    name,
    setName,
    batchId,
    setBatchId,
    commandText,
    setCommandText,
    nodeReq,
    advancedOpen,
    setAdvancedOpen,
    submitting,
  } = form;
  const summary = [
    form.priorityText.trim() && t.newJob.priority + ' ' + form.priorityText.trim(),
    form.maxRetries !== undefined && t.newJob.maxRetries + ' ' + form.maxRetries,
    form.minVramMb > 0 && t.newJob.minVram + ' ' + form.minVramMb,
    form.minDiskGb > 0 && t.jobActions.minDisk + ' ' + form.minDiskGb,
    form.requireTagsText.trim() && t.jobConfig.tags,
    form.dependsOnText.trim() && t.newJob.dependencyLabel,
    form.envPairs.length > 0 && t.nodes.envVars + ' × ' + form.envPairs.length,
    form.collectGlob.trim() && t.newJob.collectGlob,
    form.cleanWorkspace && t.newJob.cleanWorkspace,
    form.injectPython && t.newJob.injectPython,
    form.notifyOn && t.newJob.notifyPolicy,
  ].filter(Boolean).join(' · ');
  const unavailable = nodeReq !== 'auto' && !nodes.some((n) => n.id === nodeReq);
  return (
    <form onSubmit={form.handleSingleSubmit} className="space-y-4">
      {/* Core Section */}
      <div className="space-y-3">
        <div>
          <FieldLabel htmlFor="job-command" required>
            {t.newJob.command}
          </FieldLabel>
          <Textarea
            id="job-command"
            aria-required="true"
            aria-describedby="job-command-hint"
            rows={2}
            value={commandText}
            onChange={(e) => setCommandText(e.target.value)}
            placeholder="uv run python train.py --epochs 50 --lr 3e-4"
            className="font-mono"
          />
          <p id="job-command-hint" className="mt-1 text-[11px] text-[var(--text-muted)]">
            {t.newJob.commandHint}
          </p>
        </div>

        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div>
            <FieldLabel htmlFor="job-name">{t.newJob.jobName}</FieldLabel>
            <Input
              id="job-name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="exp-v1-baseline"
            />
          </div>
          <div>
            <FieldLabel htmlFor="job-batch-id">{t.newJob.batchId}</FieldLabel>
            <Input
              id="job-batch-id"
              value={batchId}
              onChange={(e) => setBatchId(e.target.value)}
              placeholder={t.newJob.batchPlaceholder}
              className="font-mono"
            />
          </div>
        </div>
      </div>

      {/* Target Section */}
      <div className="border-t border-[var(--border-hairline)] pt-3">
        <div className="grid grid-cols-[minmax(0,1fr)_5rem] gap-3 sm:grid-cols-[minmax(0,1fr)_6rem]">
          <TargetFields form={form} nodes={nodes} />
          <WorkDirField form={form} mode="create" />
        </div>
      </div>

      {/* Collapsible Advanced */}
      <div className="border-t border-[var(--border-hairline)] pt-3">
        <button
          type="button"
          aria-expanded={advancedOpen}
          onClick={() => setAdvancedOpen((v) => !v)}
          className="flex min-h-8 flex-wrap items-center gap-1.5 text-left text-xs font-medium text-[var(--text-secondary)] hover:text-[var(--text-primary)] cursor-pointer"
        >
          {advancedOpen ? (
            <ChevronDown className="h-3.5 w-3.5" />
          ) : (
            <ChevronRight className="h-3.5 w-3.5" />
          )}
          {t.newJob.sectionAdvanced}
          {!advancedOpen && summary && <span className="text-[11px] font-normal text-[var(--text-muted)]">{summary}</span>}
        </button>

        {advancedOpen && <AdvancedOptions form={form} notifiers={notifiers} />}
      </div>
      <div className="sticky -bottom-4 -mx-5 flex items-center justify-end gap-2 border-t border-[var(--border-hairline)] bg-[var(--bg-raised)] px-5 py-3">
        <Button type="button" variant="outline" onClick={onClose}>
          {t.newJob.cancel}
        </Button>
        <Button type="submit" disabled={submitting || unavailable}>
          {submitting ? t.newJob.submitting : t.newJob.submit}
        </Button>
      </div>
    </form>
  );
}
