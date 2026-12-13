import type { Notifier } from '../../types';
import { useI18n } from '../../i18n';
import type { NewJobForm } from '../../hooks/useNewJobForm';
import { FieldLabel, Input } from '../ui/input';
import { LimitFields, TagsField } from './RequirementFields';
import { JobPolicies } from './JobPolicies';

export function AdvancedOptions({ form, notifiers }: { form: NewJobForm; notifiers: Notifier[] }) {
  const { t } = useI18n();
  const {
    dependsOnText,
    setDependsOnText,
    collectGlob,
    setCollectGlob,
    priority,
    setPriority,
    maxRetries,
    setMaxRetries,
    cleanWorkspace,
    setCleanWorkspace,
    injectPython,
    setInjectPython,
  } = form;
  return (
    <div className="mt-3 space-y-3">
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div>
          <FieldLabel htmlFor="job-depends-on">{t.newJob.dependsOn}</FieldLabel>
          <Input
            id="job-depends-on"
            value={dependsOnText}
            onChange={(e) => setDependsOnText(e.target.value)}
            placeholder="prep-data, j-a1b2c3"
            className="font-mono"
          />
        </div>
        <div>
          <FieldLabel htmlFor="job-collect-glob">{t.newJob.collectGlob}</FieldLabel>
          <Input
            id="job-collect-glob"
            value={collectGlob}
            onChange={(e) => setCollectGlob(e.target.value)}
            placeholder="*.json,*.png"
            className="font-mono"
          />
        </div>
      </div>

      <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <LimitFields form={form} />
        <div>
          <FieldLabel htmlFor="job-priority">{t.newJob.priority}</FieldLabel>
          <Input
            id="job-priority"
            type="number"
            value={priority}
            onChange={(e) => setPriority(Number(e.target.value))}
            className="tabular-nums"
          />
        </div>
        <div>
          <FieldLabel htmlFor="job-max-retries">{t.newJob.maxRetries}</FieldLabel>
          <Input
            id="job-max-retries"
            type="number"
            min={0}
            max={10}
            value={maxRetries ?? ''}
            placeholder={
              form.defaults
                ? t.newJob.inherit + ' · ' + form.defaults.default_max_retries
                : t.newJob.inherit
            }
            onChange={(e) =>
              setMaxRetries(e.target.value === '' ? undefined : Number(e.target.value))
            }
            className="tabular-nums"
          />
        </div>
        <TagsField form={form} />
      </div>

      <JobPolicies form={form} notifiers={notifiers} />
      <div className="flex flex-wrap gap-x-5 gap-y-3">
        {[
          { label: t.newJob.cleanWorkspace, value: cleanWorkspace, set: setCleanWorkspace },
          { label: t.newJob.injectPython, value: injectPython, set: setInjectPython },
        ].map(({ label, value, set }) => (
          <label key={label} className="flex cursor-pointer items-center gap-2 text-xs text-[var(--text-secondary)]">
            <input
              type="checkbox"
              checked={value}
              onChange={(e) => set(e.target.checked)}
              className="h-3.5 w-3.5 shrink-0 rounded border-[var(--border-strong)] accent-[var(--accent)]"
            />
            <span>{label}</span>
          </label>
        ))}
      </div>
    </div>
  );
}
