import { Sliders } from 'lucide-react';
import { useI18n } from '../../i18n';
import type { SystemSettings } from '../../types';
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

export function MonitoringSection({ settings, disabled, saved, update }: Props) {
  const { t } = useI18n();
  return (
    <Card className="divide-y divide-[var(--border-hairline)] overflow-hidden">
      <SectionHeader
        icon={<Sliders className="h-3.5 w-3.5 text-[var(--text-muted)]" />}
        title={t.settings.monitoringTitle}
        right={<SavedPill saved={saved} section="monitoring" />}
      />

      <SettingRow
        label={t.settings.sampleIntervalLabel}
        tip={t.settings.sampleIntervalTip}
        desc={t.settings.sampleIntervalDesc}
      >
        <Tabs
          value={String(settings.usage_sample_interval_sec)}
          onValueChange={(v) => update('monitoring', 'usage_sample_interval_sec', Number(v))}
        >
          <TabsList aria-label={t.settings.sampleIntervalLabel} className="tabular-nums">
            <TabsTrigger value="5" disabled={disabled}>
              5s
            </TabsTrigger>
            <TabsTrigger value="10" disabled={disabled}>
              10s
            </TabsTrigger>
            <TabsTrigger value="30" disabled={disabled}>
              30s
            </TabsTrigger>
            <TabsTrigger value="60" disabled={disabled}>
              60s
            </TabsTrigger>
          </TabsList>
        </Tabs>
      </SettingRow>

      <SettingRow
        label={t.settings.retentionLabel}
        tip={t.settings.retentionTip}
        desc={t.settings.retentionDesc}
      >
        <UnitNumberInput
          label={t.settings.retentionLabel}
          value={settings.usage_retention_hours}
          min={1}
          max={720}
          unit={t.policies.hourUnit}
          disabled={disabled}
          onCommit={(v) => update('monitoring', 'usage_retention_hours', v)}
        />
      </SettingRow>
    </Card>
  );
}
