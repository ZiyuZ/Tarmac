import { Cpu } from 'lucide-react';
import { interpolate, useI18n } from '../../i18n';
import type { BatchFailurePolicy, SystemSettings } from '../../types';
import type { SectionKey, UpdateSetting } from '../../hooks/useSystemSettings';
import { Card } from '../ui/card';
import { Switch } from '../ui/switch';
import { Tabs, TabsList, TabsTrigger } from '../ui/tabs';
import { NumericStepper, UnitNumberInput } from './inputs';
import { SavedPill, SectionHeader, SettingRow } from './shared';

interface Props {
  settings: SystemSettings;
  disabled: boolean;
  saved: SectionKey | null;
  update: UpdateSetting;
}

export function SchedulingSection({ settings, disabled, saved, update }: Props) {
  const { t } = useI18n();
  const onFailureDescription = [
    t.policies.continue + ' · ' + t.settings.onFailureDesc_continue,
    t.policies.stop_batch + ' · ' + t.settings.onFailureDesc_stop_batch,
  ].join('\n\n');
  return (
    <Card className="divide-y divide-[var(--border-hairline)] overflow-hidden">
      <SectionHeader
        icon={<Cpu className="h-3.5 w-3.5 text-[var(--text-muted)]" />}
        title={t.settings.schedulingTitle}
        right={<SavedPill saved={saved} section="scheduling" />}
      />

      <SettingRow
        label={t.settings.defaultMaxRetriesLabel}
        desc={
          settings.default_max_retries === 0
            ? t.settings.noAutomaticRetry
            : interpolate(t.settings.defaultMaxRetriesDesc, { count: settings.default_max_retries + 1 })
        }
      >
        <NumericStepper
          value={settings.default_max_retries}
          min={0}
          max={10}
          disabled={disabled}
          onChange={(v) => update('scheduling', 'default_max_retries', v)}
        />
      </SettingRow>

      <SettingRow label={t.settings.defaultOnFailureLabel} tip={onFailureDescription}>
        <Tabs
          value={settings.default_on_failure}
          onValueChange={(v) => update('scheduling', 'default_on_failure', v as BatchFailurePolicy)}
        >
          <TabsList aria-label={t.settings.defaultOnFailureLabel}>
            <TabsTrigger value="continue" disabled={disabled}>
              {t.policies.continue}
            </TabsTrigger>
            <TabsTrigger value="stop_batch" disabled={disabled}>
              {t.policies.stop_batch}
            </TabsTrigger>
          </TabsList>
        </Tabs>
      </SettingRow>

      <SettingRow label={t.settings.cancelGraceLabel} tip={t.settings.cancelGraceTip}>
        <UnitNumberInput
          label={t.settings.cancelGraceLabel}
          value={settings.cancel_grace_seconds}
          min={1}
          max={120}
          unit={t.policies.secUnit}
          disabled={disabled}
          onCommit={(v) => update('scheduling', 'cancel_grace_seconds', v)}
        />
      </SettingRow>

      <SettingRow
        label={t.settings.externalBusyLabel}
        tip={t.settings.externalBusyTip}
        desc={t.settings.externalBusyDesc}
      >
        <UnitNumberInput
          label={t.settings.externalBusyLabel}
          value={settings.external_gpu_busy_percent}
          min={0}
          max={100}
          unit="%"
          disabled={disabled}
          onCommit={(v) => update('scheduling', 'external_gpu_busy_percent', v)}
        />
      </SettingRow>

      <SettingRow
        label={t.settings.restrictWritesLabel}
        desc={t.settings.restrictWritesDesc}
        tip={t.settings.restrictWritesTip}
      >
        <Switch
          aria-label={t.settings.restrictWritesLabel}
          checked={settings.restrict_writes}
          disabled={disabled}
          onCheckedChange={(value) => update('scheduling', 'restrict_writes', value)}
        />
      </SettingRow>
    </Card>
  );
}
