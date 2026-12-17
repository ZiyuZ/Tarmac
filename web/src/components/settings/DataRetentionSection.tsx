import { useEffect, useState } from 'react';
import { Database } from 'lucide-react';
import { interpolate, useI18n } from '../../i18n';
import type { SystemSettings } from '../../types';
import type { SectionKey, UpdateSetting } from '../../hooks/useSystemSettings';
import { Card } from '../ui/card';
import { Tabs, TabsList, TabsTrigger } from '../ui/tabs';
import { NumericStepper, UnitNumberInput } from './inputs';
import { SavedPill, SectionHeader, SettingRow } from './shared';

interface Props {
  settings: SystemSettings;
  disabled: boolean;
  saved: SectionKey | null;
  update: UpdateSetting;
}

export function DataRetentionSection({ settings, disabled, saved, update }: Props) {
  const { t } = useI18n();
  const digits = settings.report_significant_digits;
  const [lastDigits, setLastDigits] = useState(digits || 6);
  useEffect(() => {
    if (digits) setLastDigits(digits);
  }, [digits]);

  return (
    <Card className="divide-y divide-[var(--border-hairline)] overflow-hidden">
      <SectionHeader
        icon={<Database className="h-3.5 w-3.5 text-[var(--text-muted)]" />}
        title={t.settings.dataRetentionTitle}
        right={<SavedPill saved={saved} section="data" />}
      />

      <SettingRow
        label={t.settings.reportDigits}
        desc={t.settings.reportDigitsDesc}
        tip={t.settings.reportDigitsTip}
      >
        <div className="flex items-center gap-2">
          <label className="flex items-center gap-1.5 text-[11px] text-[var(--text-secondary)]">
            <input
              type="checkbox"
              disabled={disabled}
              checked={digits === 0}
              onChange={(e) =>
                update('data', 'report_significant_digits', e.target.checked ? 0 : lastDigits)
              }
              className="size-3.5 accent-[var(--accent)]"
            />
            {t.settings.originalPrecision}
          </label>
          <NumericStepper
            label={t.settings.reportDigits}
            disabled={disabled || digits === 0}
            value={digits || lastDigits}
            min={3}
            max={12}
            onChange={(v) => update('data', 'report_significant_digits', v)}
          />
        </div>
      </SettingRow>

      <SettingRow label={t.settings.artifactLimitLabel} tip={t.settings.artifactLimitTip}>
        <UnitNumberInput
          label={t.settings.artifactLimitLabel}
          value={settings.artifact_max_mb}
          min={1}
          max={2048}
          unit="MB"
          disabled={disabled}
          onCommit={(v) => update('data', 'artifact_max_mb', v)}
        />
      </SettingRow>

      <SettingRow
        label={t.settings.autoArchiveLabel}
        desc={t.settings.autoArchiveDesc}
        tip={t.settings.autoArchiveTip}
      >
        <Tabs
          value={String(settings.auto_archive_hours)}
          activationMode="manual"
          onValueChange={(value) =>
            update(
              'data',
              'auto_archive_hours',
              Number(value) as SystemSettings['auto_archive_hours'],
            )
          }
        >
          <TabsList
            aria-label={t.settings.autoArchiveLabel}
            className="h-auto max-w-full flex-wrap"
          >
            {(
              [
                [0, t.settings.off],
                [24, t.settings.autoArchive24],
                [72, interpolate(t.settings.days, { days: 3 })],
                [168, interpolate(t.settings.days, { days: 7 })],
              ] as const
            ).map(([hours, label]) => (
              <TabsTrigger
                key={hours}
                value={String(hours)}
                disabled={disabled}
                className="px-2 py-1.5"
              >
                {label}
              </TabsTrigger>
            ))}
          </TabsList>
        </Tabs>
      </SettingRow>
    </Card>
  );
}
