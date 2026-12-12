import { ChevronDown, ChevronRight } from 'lucide-react';
import type { Node, Notifier } from '../../types';
import { useI18n } from '../../i18n';
import type { NewJobForm } from '../../hooks/useNewJobForm';
import { Button } from '../ui/button';
import { Input, Textarea } from '../ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../ui/select';
import { AdvancedOptions } from './AdvancedOptions';

interface Props {
  form: NewJobForm;
  nodes: Node[];
  notifiers: Notifier[];
  onClose: () => void;
}

export function SingleJobForm({ form, nodes, notifiers, onClose }: Props) {
  const { t } = useI18n();
  const {
    name, setName, batchId, setBatchId, commandText, setCommandText, workDir, setWorkDir,
    nodeReq, setNodeReq, gpus, setGpus, advancedOpen, setAdvancedOpen, submitting,
  } = form;
  const unavailable = nodeReq !== 'auto' && !nodes.some((n) => n.id === nodeReq);
  return (
    <form onSubmit={form.handleSingleSubmit} className="space-y-4">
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
                {unavailable && (
                  <SelectItem value={nodeReq}>{nodeReq} ({t.jobActions.missingNode})</SelectItem>
                )}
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

        {advancedOpen && <AdvancedOptions form={form} notifiers={notifiers} />}
      </div>
      <div className="flex items-center justify-end gap-2 border-t border-[var(--border-hairline)] pt-3">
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
