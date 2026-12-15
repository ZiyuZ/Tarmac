import { Bell } from 'lucide-react';
import { useI18n } from '../../i18n';
import type { NotifyPolicy, SystemSettings } from '../../types';
import type { SectionKey, UpdateSetting } from '../../hooks/useSystemSettings';
import { Card } from '../ui/card';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../ui/select';
import { Switch } from '../ui/switch';
import { UnitNumberInput } from './inputs';
import { SavedPill, SectionHeader, SettingRow } from './shared';

interface Props {
  settings: SystemSettings;
  disabled: boolean;
  saved: SectionKey | null;
  update: UpdateSetting;
}

const NOTIFY_POLICIES: NotifyPolicy[] = [
  'smart',
  'batch_only',
  'every_job',
  'failure_only',
  'none',
];

export function NotificationsSection({ settings, disabled, saved, update }: Props) {
  const { t } = useI18n();
  const notifyOnDescriptionMap: Record<NotifyPolicy, string> = {
    smart: t.settings.notifyOnDesc_smart,
    batch_only: t.settings.notifyOnDesc_batch_only,
    every_job: t.settings.notifyOnDesc_every_job,
    failure_only: t.settings.notifyOnDesc_failure_only,
    none: t.settings.notifyOnDesc_none,
  };
  return (
    <Card className="divide-y divide-[var(--border-hairline)] overflow-hidden">
      <SectionHeader
        icon={<Bell className="h-3.5 w-3.5 text-[var(--text-muted)]" />}
        title={t.settings.notificationsTitle}
        right={<SavedPill saved={saved} section="notifications" />}
      />

      <SettingRow
        label={t.settings.defaultNotifyOnLabel}
        tip={NOTIFY_POLICIES.map((p) => t.policies[p] + ' · ' + notifyOnDescriptionMap[p]).join(
          '\n\n',
        )}
      >
        <Select
          disabled={disabled}
          value={settings.default_notify_on}
          onValueChange={(v) => update('notifications', 'default_notify_on', v as NotifyPolicy)}
        >
          <SelectTrigger aria-label={t.settings.defaultNotifyOnLabel} className="w-36">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {NOTIFY_POLICIES.map((p) => (
              <SelectItem key={p} value={p}>
                {t.policies[p]}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </SettingRow>

      <SettingRow
        label={t.settings.notifyOnWebCancel}
        desc={t.settings.notifyOnWebCancelDesc}
        tip={t.settings.notifyOnWebCancelTip}
      >
        <Switch
          aria-label={t.settings.notifyOnWebCancel}
          checked={settings.notify_on_web_cancel}
          disabled={disabled}
          onCheckedChange={(value) => update('notifications', 'notify_on_web_cancel', value)}
        />
      </SettingRow>

      <SettingRow
        label={t.settings.notifyTTL}
        desc={t.settings.notifyTTLDesc}
        tip={t.settings.notifyTTLTip}
      >
        <UnitNumberInput
          label={t.settings.notifyTTL}
          value={settings.notify_ttl_minutes}
          min={1}
          max={1440}
          unit={t.settings.minutesUnit}
          disabled={disabled}
          onCommit={(v) => update('notifications', 'notify_ttl_minutes', v)}
        />
      </SettingRow>

      <SettingRow label={t.settings.debounceLabel} tip={t.settings.debounceTip}>
        <UnitNumberInput
          label={t.settings.debounceLabel}
          value={settings.default_notify_debounce_sec}
          min={0}
          max={600}
          unit={t.policies.secUnit}
          disabled={disabled}
          onCommit={(v) => update('notifications', 'default_notify_debounce_sec', v)}
        />
      </SettingRow>

      <SettingRow label={t.settings.artifactLimitLabel} tip={t.settings.artifactLimitTip}>
        <UnitNumberInput
          label={t.settings.artifactLimitLabel}
          value={settings.artifact_max_mb}
          min={1}
          max={2048}
          unit="MB"
          disabled={disabled}
          onCommit={(v) => update('notifications', 'artifact_max_mb', v)}
        />
      </SettingRow>
    </Card>
  );
}
