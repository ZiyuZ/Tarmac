import { WifiOff } from 'lucide-react';
import { useI18n } from '../i18n';
import { useSystemSettings } from '../hooks/useSystemSettings';
import type { Theme } from '../hooks/useTheme';
import { Button } from './ui/button';
import { Alert } from './ui/alert';
import { LoadingState } from './ui/loading-state';
import { AppearanceSection, ChartSection } from './settings/AppearanceSection';
import { DangerSection } from './settings/DangerSection';
import { DataRetentionSection } from './settings/DataRetentionSection';
import { MonitoringSection } from './settings/MonitoringSection';
import { NotificationsSection } from './settings/NotificationsSection';
import { SchedulingSection } from './settings/SchedulingSection';

export function SettingsView({
  theme,
  onSetTheme,
}: {
  theme: Theme;
  onSetTheme: (theme: Theme) => void;
}) {
  const { t } = useI18n();
  const { settings, savedSection, canEdit, connected, fetchFailed, reload, updateSetting } =
    useSystemSettings();
  const controls = { disabled: !canEdit, saved: savedSection };
  const operations = settings && { ...controls, settings, update: updateSetting };
  return (
    <div className="@container h-full min-h-0 overflow-y-auto pb-4">
      <div className="mx-auto max-w-5xl space-y-3">
        <p className="text-xs text-[var(--text-muted)]">{t.settings.appearanceDesc}</p>
        {(!connected || fetchFailed) && (
          <Alert tone="warning" className="flex items-center gap-2.5">
            <WifiOff className="size-3.5 shrink-0" />
            {fetchFailed && connected ? (
              <Button type="button" size="sm" variant="ghost" onClick={reload}>
                {t.settings.retryRead}
              </Button>
            ) : (
              t.settings.offlineNotice
            )}
          </Alert>
        )}
        {!settings && connected && !fetchFailed && <LoadingState />}
        {operations && (
          <div className="grid items-start gap-3 @min-[900px]:grid-cols-2">
            <div className="space-y-3">
              <AppearanceSection {...controls} theme={theme} onSetTheme={onSetTheme} />
              <ChartSection {...controls} />
              <MonitoringSection {...operations} />
            </div>
            <div className="space-y-3">
              <SchedulingSection {...operations} />
              <DataRetentionSection {...operations} />
              <NotificationsSection {...operations} />
            </div>
            <DangerSection {...operations} />
          </div>
        )}
      </div>
    </div>
  );
}
