import type { BatchFailurePolicy, Notifier, NotifyPolicy } from '../../types';
import { useI18n } from '../../i18n';
import type { NewJobForm } from '../../hooks/useNewJobForm';
import { notifierParts } from '../../batchConfig';
import { retentionDuration } from '../TemporaryBadge';
import { FieldLabel, Input } from '../ui/input';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../ui/select';

interface Props {
  form: Pick<NewJobForm, 'onFailure' | 'setOnFailure' | 'notifyOn' | 'setNotifyOn' | 'notifierRef' | 'setNotifierRef'>
    & Partial<Pick<NewJobForm, 'defaults' | 'ttl' | 'setTTL' | 'existingBatch'>>;
  notifiers: Notifier[];
  editing?: boolean;
}

export function JobPolicies({ form, notifiers, editing = false }: Props) {
  const { t } = useI18n();
  const { defaults, onFailure, setOnFailure, notifyOn, setNotifyOn, notifierRef, setNotifierRef } =
    form;
  const inherited = (policy?: NotifyPolicy | BatchFailurePolicy) =>
    policy ? t.newJob.inherit + ' · ' + t.policies[policy] : t.newJob.inherit;
  const { channel, target, required, unavailable } = notifierParts(notifierRef, notifiers);
  const locked = !editing && !!form.existingBatch;
  return (
    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
      <div>
        <FieldLabel htmlFor="job-on-failure">{t.newJob.onFailure}</FieldLabel>
        <Select
          disabled={locked}
          value={onFailure ?? 'inherit'}
          onValueChange={(v) =>
            setOnFailure(v === 'inherit' ? undefined : (v as BatchFailurePolicy))
          }
        >
          <SelectTrigger id="job-on-failure">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {!editing && <SelectItem value="inherit">{inherited(defaults?.default_on_failure)}</SelectItem>}
            <SelectItem value="continue">{t.policies.continue}</SelectItem>
            <SelectItem value="stop_batch">{t.policies.stop_batch}</SelectItem>
          </SelectContent>
        </Select>
      </div>
      <div>
        <FieldLabel htmlFor="job-notify-policy">{t.newJob.notifyPolicy}</FieldLabel>
        <Select
          disabled={locked}
          value={notifyOn ?? 'inherit'}
          onValueChange={(v) => setNotifyOn(v === 'inherit' ? undefined : (v as NotifyPolicy))}
        >
          <SelectTrigger id="job-notify-policy">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {!editing && <SelectItem value="inherit">{inherited(defaults?.default_notify_on)}</SelectItem>}
            <SelectItem value="smart">{t.policies.smart}</SelectItem>
            <SelectItem value="batch_only">{t.policies.batch_only}</SelectItem>
            <SelectItem value="every_job">{t.policies.every_job}</SelectItem>
            <SelectItem value="failure_only">{t.policies.failure_only}</SelectItem>
            <SelectItem value="none">{t.policies.none}</SelectItem>
          </SelectContent>
        </Select>
      </div>
      {editing && notifyOn && (
        <p className="-mt-1.5 text-[11px] text-[var(--text-muted)] sm:col-span-2">
          {t.settings[`notifyOnDesc_${notifyOn}`]}
        </p>
      )}
      <div>
        <FieldLabel htmlFor="job-notifier">{t.newJob.notifierChannel}</FieldLabel>
        <Select disabled={locked} value={channel ? ':' + channel : 'unset'} onValueChange={value =>
          setNotifierRef(value === 'unset' ? '' : value.slice(1))}>
          <SelectTrigger id="job-notifier"><SelectValue /></SelectTrigger>
          <SelectContent>
            <SelectItem value="unset">{t.newJob.noChannel}</SelectItem>
            {unavailable && <SelectItem value={':' + channel} disabled>{channel} · {t.newJob.unavailable}</SelectItem>}
            {notifiers.filter(n => n.enabled).map(n =>
              <SelectItem key={n.name} value={':' + n.name}>{n.name}</SelectItem>)}
          </SelectContent>
        </Select>
      </div>
      <div>
        <FieldLabel htmlFor="job-recipient" required={required}>{t.newJob.recipient}</FieldLabel>
        <Input id="job-recipient" disabled={locked || !channel} spellCheck={false} autoComplete="off"
          className="font-mono" value={target} placeholder={required ? t.newJob.recipientHint : t.newJob.optionalRecipient}
          onChange={e => setNotifierRef(channel + (e.target.value ? ':' + e.target.value : ''))} />
        {required && !target.trim() && (
          <p className="mt-1.5 text-xs text-[var(--warning-text)]">{t.newJob.specifyRecipient}</p>
        )}
      </div>
      {!editing && !form.existingBatch && (
        <div className="col-span-full flex flex-wrap items-center justify-between gap-2">
          <label htmlFor="job-retention" className="text-xs text-[var(--text-secondary)]">{t.retention.policy}</label>
          <Select value={String(form.ttl)} onValueChange={v => form.setTTL?.(Number(v))}>
            <SelectTrigger id="job-retention" className="w-auto min-w-36"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value="0">{t.retention.global}</SelectItem>
              {[900, 3600, 21600, 86400].map(seconds => (
                <SelectItem key={seconds} value={String(seconds)}>{t.retention.temporary} · {retentionDuration(seconds)}</SelectItem>
              ))}
            </SelectContent>
          </Select>
          {!!form.ttl && <p className="basis-full text-[11px] text-[var(--text-muted)]">{t.retention.info}</p>}
        </div>
      )}
      {form.existingBatch && (
        <p className="col-span-full text-xs text-[var(--text-muted)]">
          {t.newJob.existingPolicies}
          {!!form.existingBatch.ttl_sec && <span className="ml-1 text-[var(--accent)]">{t.retention.temporary} · {retentionDuration(form.existingBatch.ttl_sec)}</span>}
        </p>
      )}
    </div>
  );
}
