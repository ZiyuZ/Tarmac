import type { JobRequirements } from '../../hooks/useJobRequirements';
import type { Node } from '../../types';
import { useI18n } from '../../i18n';
import { FieldLabel, Input } from '../ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../ui/select';

export function TargetFields({ form, nodes }: { form: JobRequirements; nodes: Node[] }) {
  const { t } = useI18n();
  const { nodeReq, setNodeReq, gpus, setGpus } = form;
  const unavailable = nodeReq !== 'auto' && !nodes.some(n => n.id === nodeReq);
  return (
    <>
      <div>
        <FieldLabel htmlFor="job-target-node">{t.newJob.targetNode}</FieldLabel>
        <Select value={nodeReq} onValueChange={setNodeReq}>
          <SelectTrigger id="job-target-node">
            <SelectValue />
          </SelectTrigger>
          <SelectContent className="max-w-[calc(100vw-2rem)] [overflow-wrap:anywhere]">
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
          value={gpus}
          onChange={(e) => setGpus(Number(e.target.value))}
          className="tabular-nums"
        />
      </div>
    </>
  );
}

export function LimitFields({ form }: { form: JobRequirements }) {
  const { t } = useI18n();
  const { minVramMb, setMinVramMb } = form;
  return (
    <>
      <div>
        <FieldLabel htmlFor="job-min-vram">{t.newJob.minVram}</FieldLabel>
        <Input
          id="job-min-vram"
          type="number"
          min={0}
          step={1}
          value={minVramMb}
          onChange={(e) => setMinVramMb(Number(e.target.value))}
          className="tabular-nums"
        />
      </div>
      <div>
        <FieldLabel htmlFor="job-min-disk">{t.jobActions.minDisk}</FieldLabel>
        <Input
          id="job-min-disk"
          type="number"
          className="tabular-nums"
          min={0}
          value={form.minDiskGb}
          onChange={(e) => form.setMinDiskGb(Number(e.target.value))}
        />
      </div>
    </>
  );
}

export function RetryField({ value, onChange, placeholder }: {
  value: number | undefined;
  onChange: (value: number | undefined) => void;
  placeholder?: string;
}) {
  const { t } = useI18n();
  return (
    <div>
      <FieldLabel htmlFor="job-max-retries">{t.newJob.maxRetries}</FieldLabel>
      <Input
        id="job-max-retries"
        type="number"
        min={0}
        required={!placeholder}
        value={value ?? ''}
        placeholder={placeholder}
        onChange={(e) => onChange(e.target.value === '' ? undefined : Number(e.target.value))}
        className="tabular-nums"
      />
    </div>
  );
}

export function TagsField({ form }: { form: JobRequirements }) {
  const { t } = useI18n();
  const { requireTagsText, setRequireTagsText } = form;
  return (
    <div className="col-span-full">
      <FieldLabel htmlFor="job-require-tags">{t.newJob.requireTags}</FieldLabel>
      <Input
        id="job-require-tags"
        value={requireTagsText}
        onChange={(e) => setRequireTagsText(e.target.value)}
        placeholder="4090, nvme"
      />
    </div>
  );
}
