import type { Notifier } from '../../types';
import { useI18n } from '../../i18n';
import type { NewJobForm } from '../../hooks/useNewJobForm';
import { FieldLabel, Input } from '../ui/input';
import { LimitFields, RetryField, TagsField } from './RequirementFields';
import { JobPolicies } from './JobPolicies';
import { JobOptionsFields } from './JobOptionsFields';

export function AdvancedOptions({ form, notifiers }: { form: NewJobForm; notifiers: Notifier[] }) {
  const { t } = useI18n();
  const { priorityText, setPriorityText, existingBatch, maxRetries, setMaxRetries } = form;
  return (
    <div className="mt-3 space-y-3">
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <LimitFields form={form} />
        <div>
          <FieldLabel htmlFor="job-priority" tip={t.newJob.priorityHint}>{t.newJob.priority}</FieldLabel>
          <Input
            id="job-priority"
            type="text"
            inputMode="numeric"
            value={priorityText}
            onChange={(e) => setPriorityText(e.target.value)}
            placeholder={existingBatch ? `${t.newJob.inherit} · ${existingBatch.priority ?? 0}` : '0'}
            className="font-mono tabular-nums"
          />
        </div>
        <RetryField
          value={maxRetries}
          onChange={setMaxRetries}
          placeholder={form.defaults ? t.newJob.inherit + ' · ' + form.defaults.default_max_retries : t.newJob.inherit}
        />
        <TagsField form={form} />
      </div>

      <JobOptionsFields form={form} />
      <JobPolicies form={form} notifiers={notifiers} />
    </div>
  );
}
