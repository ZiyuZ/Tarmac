import { ChevronDown, ChevronRight } from 'lucide-react';
import type { Node, Notifier } from '../../types';
import { useI18n } from '../../i18n';
import type { NewJobForm } from '../../hooks/useNewJobForm';
import { Button } from '../ui/button';
import { FieldLabel, Input, Textarea } from '../ui/input';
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
    name,
    setName,
    batchId,
    setBatchId,
    commandText,
    setCommandText,
    workDir,
    setWorkDir,
    nodeReq,
    setNodeReq,
    gpus,
    setGpus,
    advancedOpen,
    setAdvancedOpen,
    submitting,
  } = form;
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
        <div className="grid grid-cols-[minmax(0,1fr)_5rem] gap-3 sm:grid-cols-[minmax(0,1fr)_6rem_minmax(0,1fr)]">
          <div>
            <FieldLabel htmlFor="job-target-node">{t.newJob.targetNode}</FieldLabel>
            <Select value={nodeReq} onValueChange={setNodeReq}>
              <SelectTrigger id="job-target-node">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="auto">{t.newJob.autoNode}</SelectItem>
                {unavailable && (
                  <SelectItem value={nodeReq}>
                    {nodeReq} ({t.jobActions.missingNode})
                  </SelectItem>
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
            <FieldLabel htmlFor="job-gpus">{t.newJob.gpus}</FieldLabel>
            <Input
              id="job-gpus"
              type="number"
              min={0}
              max={16}
              value={gpus}
              onChange={(e) => setGpus(Number(e.target.value))}
              className="tabular-nums"
            />
          </div>
          <div className="col-span-full sm:col-span-1">
            <FieldLabel htmlFor="job-work-dir">{t.newJob.workDir}</FieldLabel>
            <Input
              id="job-work-dir"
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
          aria-expanded={advancedOpen}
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
