import { useEffect, useRef } from 'react';
import { Cpu } from 'lucide-react';
import { useI18n } from '../../i18n';
import type { BatchFailurePolicy, SystemSettings } from '../../types';
import type { SectionKey, UpdateSetting } from '../../hooks/useSystemSettings';
import { Card } from '../ui/card';
import { Tabs, TabsList, TabsTrigger } from '../ui/tabs';
import { NumericStepper, UnitNumberInput } from './inputs';
import { SavedPill, SectionHeader, SettingRow } from './shared';

interface Props {
  settings: SystemSettings;
  showLimit: boolean;
  disabled: boolean;
  saved: SectionKey | null;
  update: UpdateSetting;
}

export function SchedulingSection({ settings, disabled, saved, update, showLimit }: Props) {
  const { t } = useI18n();
  const limit = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (showLimit) {
      limit.current?.focus({ preventScroll: true });
      limit.current?.scrollIntoView({ block: 'center' });
    }
  }, [showLimit]);
  const onFailureDescription =
    settings.default_on_failure === 'stop_batch'
      ? t.settings.onFailureDesc_stop_batch
      : t.settings.onFailureDesc_continue;
  return (
    <Card className="divide-y divide-[var(--border-hairline)] overflow-hidden">
      <SectionHeader
        icon={<Cpu className="h-3.5 w-3.5 text-[var(--text-muted)]" />}
        title={t.settings.schedulingTitle}
        right={<SavedPill saved={saved} section="scheduling" />}
      />

      <SettingRow
        label={t.settings.defaultMaxRetriesLabel}
        tip={t.settings.defaultMaxRetriesTip}
        desc={t.settings.defaultMaxRetriesDesc}
      >
        <NumericStepper
          value={settings.default_max_retries}
          min={0}
          max={10}
          disabled={disabled}
          onChange={(v) => update('scheduling', 'default_max_retries', v)}
        />
      </SettingRow>

      <SettingRow grow label={t.settings.defaultOnFailureLabel} desc={onFailureDescription}>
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

      <SettingRow
        label={t.settings.cancelGraceLabel}
        tip={t.settings.cancelGraceTip}
        desc={t.settings.cancelGraceDesc}
      >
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

      <div
        ref={limit}
        tabIndex={-1}
        role="group"
        aria-label={t.settings.externalBusyLabel}
        className="focus:bg-[var(--accent-soft)] focus:outline-none"
      >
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
      </div>
    </Card>
  );
}
