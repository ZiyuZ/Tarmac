import { Bell } from 'lucide-react';
import { useI18n } from '../../i18n';
import type { NotifyPolicy, SystemSettings } from '../../types';
import type { SectionKey, UpdateSetting } from '../../hooks/useSystemSettings';
import { Card } from '../ui/card';
import { Tabs, TabsList, TabsTrigger } from '../ui/tabs';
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
        grow
        label={t.settings.defaultNotifyOnLabel}
        desc={notifyOnDescriptionMap[settings.default_notify_on]}
      >
        <Tabs
          value={settings.default_notify_on}
          onValueChange={(v) => update('notifications', 'default_notify_on', v as NotifyPolicy)}
        >
          <TabsList aria-label={t.settings.defaultNotifyOnLabel} className="h-auto min-h-8 flex-wrap">
            {NOTIFY_POLICIES.map((p) => (
              <TabsTrigger key={p} value={p} className="py-1.5" disabled={disabled}>
                {t.policies[p]}
              </TabsTrigger>
            ))}
          </TabsList>
        </Tabs>
      </SettingRow>

      <SettingRow
        label={t.settings.debounceLabel}
        tip={t.settings.debounceTip}
        desc={t.settings.debounceDesc}
      >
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

      <SettingRow
        label={t.settings.artifactLimitLabel}
        tip={t.settings.artifactLimitTip}
        desc={t.settings.artifactLimitDesc}
      >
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
