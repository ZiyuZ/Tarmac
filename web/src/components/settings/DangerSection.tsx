import { TriangleAlert } from 'lucide-react';
import type { SectionKey, UpdateSetting } from '../../hooks/useSystemSettings';
import { interpolate, useI18n } from '../../i18n';
import type { SystemSettings } from '../../types';
import { Card } from '../ui/card';
import { useFeedback } from '../ui/feedback';
import { Tabs, TabsList, TabsTrigger } from '../ui/tabs';
import { SavedPill, SectionHeader, SettingRow } from './shared';

interface Props {
  settings: SystemSettings;
  disabled: boolean;
  saved: SectionKey | null;
  update: UpdateSetting;
}

export function DangerSection({ settings, disabled, saved, update }: Props) {
  const { t } = useI18n();
  const { confirm } = useFeedback();
  const current = settings.auto_purge_days;

  async function changeRetention(value: string) {
    const days = Number(value) as SystemSettings['auto_purge_days'];
    if (days > 0 && (current === 0 || days < current)) {
      const accepted = await confirm({
        title: t.settings.autoPurgeConfirmTitle,
        description: interpolate(t.settings.autoPurgeConfirmDesc, { days }),
        confirmLabel: t.settings.autoPurgeConfirm,
        destructive: true,
      });
      if (!accepted) return;
    }
    update('danger', 'auto_purge_days', days);
  }

  return (
    <Card className="divide-y divide-[var(--border-hairline)] overflow-hidden border-[var(--danger-border)] @min-[900px]:col-span-2">
      <SectionHeader
        icon={<TriangleAlert className="size-3.5 text-[var(--danger-text)]" />}
        title={t.settings.dangerTitle}
        right={<SavedPill saved={saved} section="danger" />}
      />
      <SettingRow
        label={t.settings.autoPurgeLabel}
        desc={t.settings.autoPurgeDesc}
        tip={t.settings.autoPurgeTip}
      >
        <Tabs value={String(current)} activationMode="manual" onValueChange={changeRetention}>
          <TabsList aria-label={t.settings.autoPurgeLabel} className="h-auto max-w-full flex-wrap">
            {([0, 7, 30, 90] as const).map((days) => (
              <TabsTrigger
                key={days}
                value={String(days)}
                disabled={disabled}
                className="px-2 py-1.5"
              >
                {days === 0 ? t.settings.off : interpolate(t.settings.days, { days })}
              </TabsTrigger>
            ))}
          </TabsList>
        </Tabs>
      </SettingRow>
    </Card>
  );
}
