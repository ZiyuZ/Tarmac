import type { JobFields } from '../../hooks/useJobFields';
import { useI18n } from '../../i18n';
import { EnvPairsEditor } from '../EnvPairsEditor';
import { Alert } from '../ui/alert';
import { FieldLabel, Input } from '../ui/input';
import { Switch } from '../ui/switch';

export function WorkDirField({ form, mode }: { form: JobFields; mode: 'create' | 'batch' | 'edit' }) {
  const { t } = useI18n();
  return (
    <div className={mode === 'batch' ? undefined : 'col-span-full'}>
      <FieldLabel htmlFor="job-work-dir">
        {mode === 'batch' ? t.newJob.batchProjectDir : t.newJob.workDir}
      </FieldLabel>
      <Input
        id="job-work-dir"
        value={form.workDir}
        onChange={(e) => form.updateFields({ workDir: e.target.value })}
        aria-describedby="job-work-dir-hint"
        placeholder="/home/user/project"
        spellCheck={false}
        className="font-mono"
      />
      <p id="job-work-dir-hint" className="mt-1 text-[11px] text-[var(--text-muted)]">
        {mode === 'edit' ? t.jobConfig.workDirHint : t.newJob.workDirHint}
      </p>
    </div>
  );
}

export function JobOptionsFields({ form }: { form: JobFields }) {
  const { t } = useI18n();
  return (
    <>
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div>
          <FieldLabel htmlFor="job-depends-on">{t.newJob.dependsOn}</FieldLabel>
          <Input
            id="job-depends-on"
            value={form.dependsOnText}
            onChange={(e) => form.updateFields({ dependsOnText: e.target.value })}
            placeholder="prep-data, j-a1b2c3"
            className="font-mono"
          />
        </div>
        <div>
          <FieldLabel htmlFor="job-collect-glob">{t.newJob.collectGlob}</FieldLabel>
          <Input
            id="job-collect-glob"
            value={form.collectGlob}
            onChange={(e) => form.updateFields({ collectGlob: e.target.value })}
            placeholder="*.json,*.png"
            className="font-mono"
          />
        </div>
      </div>
      <div className="flex flex-wrap gap-x-5 gap-y-2">
        {(['cleanWorkspace', 'injectPython'] as const).map(key => (
          <label key={key} className="inline-flex cursor-pointer items-center gap-2 text-xs text-[var(--text-secondary)]">
            <Switch
              checked={form[key]}
              onCheckedChange={(checked) => form.updateFields({ [key]: checked })}
            />
            {t.newJob[key]}
          </label>
        ))}
      </div>
      {form.missingCleanDir ? (
        <Alert>{t.jobConfig.cleanNeedsDir}</Alert>
      ) : form.workspaceCleaned && form.cleanWorkspace && (
        <p className="text-[11px] text-[var(--text-muted)]">{t.jobConfig.workspaceCleaned}</p>
      )}
      <EnvPairsEditor envPairs={form.envPairs} setEnvPairs={form.setEnvPairs} maskValues />
      {!form.validEnv && <Alert>{t.jobConfig.envInvalid}</Alert>}
    </>
  );
}
