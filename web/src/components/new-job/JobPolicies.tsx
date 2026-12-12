import type { BatchFailurePolicy, Notifier, NotifyPolicy } from '../../types';
import { useI18n } from '../../i18n';
import type { NewJobForm } from '../../hooks/useNewJobForm';
import { FieldLabel, Input } from '../ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../ui/select';

export function JobPolicies({ form, notifiers }: { form: NewJobForm; notifiers: Notifier[] }) {
  const { t } = useI18n();
  const { defaults, onFailure, setOnFailure, notifyOn, setNotifyOn, notifierRef, setNotifierRef } =
    form;
  const inherited = (policy?: NotifyPolicy | BatchFailurePolicy) =>
    policy ? t.newJob.inherit + ' · ' + t.policies[policy] : t.newJob.inherit;
  const [channel, ...target] = notifierRef.split(':');
  const missingTarget =
    notifyOn !== 'none' &&
    !target.join(':').trim() &&
    notifiers.some((n) => n.name === channel.trim() && n.config.require_target);
  return (
    <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
      <div>
        <FieldLabel htmlFor="job-on-failure">{t.newJob.onFailure}</FieldLabel>
        <Select
          value={onFailure ?? 'inherit'}
          onValueChange={(v) =>
            setOnFailure(v === 'inherit' ? undefined : (v as BatchFailurePolicy))
          }
        >
          <SelectTrigger id="job-on-failure">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="inherit">{inherited(defaults?.default_on_failure)}</SelectItem>
            <SelectItem value="continue">{t.policies.continue}</SelectItem>
            <SelectItem value="stop_batch">{t.policies.stop_batch}</SelectItem>
          </SelectContent>
        </Select>
      </div>
      <div>
        <FieldLabel htmlFor="job-notify-policy">{t.newJob.notifyPolicy}</FieldLabel>
        <Select
          value={notifyOn ?? 'inherit'}
          onValueChange={(v) => setNotifyOn(v === 'inherit' ? undefined : (v as NotifyPolicy))}
        >
          <SelectTrigger id="job-notify-policy">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="inherit">{inherited(defaults?.default_notify_on)}</SelectItem>
            <SelectItem value="smart">{t.policies.smart}</SelectItem>
            <SelectItem value="batch_only">{t.policies.batch_only}</SelectItem>
            <SelectItem value="every_job">{t.policies.every_job}</SelectItem>
            <SelectItem value="failure_only">{t.policies.failure_only}</SelectItem>
            <SelectItem value="none">{t.policies.none}</SelectItem>
          </SelectContent>
        </Select>
      </div>
      <div>
        <FieldLabel htmlFor="job-notifier-preset">{t.newJob.notifierPreset}</FieldLabel>
        <Input
          id="job-notifier-preset"
          list="tarmac-notifiers-list"
          value={notifierRef}
          onChange={(e) => setNotifierRef(e.target.value)}
          placeholder={t.newJob.notifierPlaceholder}
        />
        <datalist id="tarmac-notifiers-list">
          {notifiers
            .filter((n) => n.enabled)
            .map((n) => (
              <option key={n.name} value={n.config.require_target ? n.name + ':' : n.name} />
            ))}
        </datalist>
        {missingTarget && (
          <p className="mt-1.5 text-xs text-[var(--warning-text)]">{t.newJob.specifyRecipient}</p>
        )}
      </div>
      {form.batchId.trim() && (
        <p className="col-span-full text-xs text-[var(--text-muted)]">
          {t.newJob.existingPolicies}
        </p>
      )}
    </div>
  );
}
