import type { BatchFailurePolicy, Notifier, NotifyPolicy } from '../../types';
import { useI18n } from '../../i18n';
import type { NewJobForm } from '../../hooks/useNewJobForm';
import { FieldLabel, Input } from '../ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../ui/select';

export function JobPolicies({ form, notifiers }: { form: NewJobForm; notifiers: Notifier[] }) {
  const { t } = useI18n();
  const { onFailure, setOnFailure, notifyOn, setNotifyOn, notifierRef, setNotifierRef } = form;
  return (
    <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
      <div>
        <FieldLabel htmlFor="job-on-failure">{t.newJob.onFailure}</FieldLabel>
        <Select value={onFailure} onValueChange={(v) => setOnFailure(v as BatchFailurePolicy)}>
          <SelectTrigger id="job-on-failure">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="continue">{t.policies.continue}</SelectItem>
            <SelectItem value="stop_batch">{t.policies.stop_batch}</SelectItem>
          </SelectContent>
        </Select>
      </div>
      <div>
        <FieldLabel htmlFor="job-notify-policy">{t.newJob.notifyPolicy}</FieldLabel>
        <Select value={notifyOn} onValueChange={(v) => setNotifyOn(v as NotifyPolicy)}>
          <SelectTrigger id="job-notify-policy">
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
        <FieldLabel htmlFor="job-notifier-preset">{t.newJob.notifierPreset}</FieldLabel>
        <Input
          id="job-notifier-preset"
          list="tarmac-notifiers-list"
          value={notifierRef}
          onChange={(e) => setNotifierRef(e.target.value)}
          placeholder={t.newJob.notifierPlaceholder}
        />
        <datalist id="tarmac-notifiers-list">
          {notifiers.map((n) => (
            <option key={n.name} value={n.name} />
          ))}
        </datalist>
      </div>
    </div>
  );
}
