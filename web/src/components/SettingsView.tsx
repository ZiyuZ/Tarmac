import { WifiOff } from 'lucide-react';
import { useI18n } from '../i18n';
import { cn } from '../lib/utils';
import { useSystemSettings } from '../hooks/useSystemSettings';
import type { Theme } from '../hooks/useTheme';
import { Alert } from './ui/alert';
import { LoadingState } from './ui/loading-state';
import { AppearanceSection } from './settings/AppearanceSection';
import { MonitoringSection } from './settings/MonitoringSection';
import { NotificationsSection } from './settings/NotificationsSection';
import { SchedulingSection } from './settings/SchedulingSection';

interface SettingsViewProps {
  theme: Theme;
  onSetTheme: (theme: Theme) => void;
  connected: boolean;
}

export function SettingsView({ theme, onSetTheme, connected }: SettingsViewProps) {
  const { t } = useI18n();
  const { settings, savedSection, error, saving, backendDisabled, updateSetting } =
    useSystemSettings(connected);
  const sectionProps = settings && {
    settings,
    disabled: backendDisabled || saving,
    saved: savedSection,
    update: updateSetting,
  };

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="min-h-0 flex-1 overflow-y-auto pr-1 pb-4">
        <div className="mx-auto w-full max-w-2xl space-y-4">
          {error && <Alert tone="danger">{error}</Alert>}

          <AppearanceSection theme={theme} onSetTheme={onSetTheme} />

          {backendDisabled && (
            <Alert tone="warning" className="flex items-center gap-2.5">
              <WifiOff className="h-3.5 w-3.5 shrink-0" />
              <span>{t.settings.offlineNotice}</span>
            </Alert>
          )}

          {!sectionProps && !backendDisabled && <LoadingState />}
          {sectionProps && (
            <div
              className={cn(
                'space-y-4 transition-opacity',
                backendDisabled && 'pointer-events-none opacity-60',
              )}
              aria-disabled={backendDisabled}
            >
              <SchedulingSection {...sectionProps} />
              <MonitoringSection {...sectionProps} />
              <NotificationsSection {...sectionProps} />
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
