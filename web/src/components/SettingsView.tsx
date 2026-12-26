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
  const operations = settings && { disabled: !canEdit, saved: savedSection, settings, update: updateSetting };
  const sections = [
    [t.settings.appearanceTitle, <AppearanceSection theme={theme} onSetTheme={onSetTheme} />],
    [t.settings.chartsTitle, <ChartSection />],
    [t.settings.monitoringTitle, operations && <MonitoringSection {...operations} />],
    [t.settings.schedulingTitle, operations && <SchedulingSection {...operations} />],
    [t.settings.dataRetentionTitle, operations && <DataRetentionSection {...operations} />],
    [t.settings.notificationsTitle, operations && <NotificationsSection {...operations} />],
    [t.settings.dangerTitle, operations && <DangerSection {...operations} />],
  ] as const;
  const panels = sections.map(([title, panel], index) => (
    <section
      key={index}
      tabIndex={-1}
      id={`settings-${index}`}
      aria-label={title}
      className="scroll-mt-14 rounded-xl focus-visible:outline-2 focus-visible:outline-[var(--accent)]"
    >
      {panel}
    </section>
  ));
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
        <nav
          aria-label={t.nav.settings}
          className="sticky top-0 z-10 flex gap-1 overflow-x-auto rounded-xl border border-[var(--border-hairline)] bg-[var(--bg-surface)] p-1 @min-[900px]:hidden"
        >
          {sections.map(([title, panel], index) =>
            panel ? (
              <Button
                key={index}
                size="sm"
                variant="ghost"
                className="shrink-0 pointer-coarse:h-9"
                onClick={() => {
                  const el = document.getElementById(`settings-${index}`);
                  el?.focus({ preventScroll: true });
                  el?.scrollIntoView({ block: 'start' });
                }}
              >
                {title}
              </Button>
            ) : null,
          )}
        </nav>
        <div className="grid items-start gap-3 @min-[900px]:grid-cols-2">
          <div className="space-y-3">{panels.slice(0, 3)}</div>
          <div className="space-y-3">{panels.slice(3, 6)}</div>
          {operations && <div className="@min-[900px]:col-span-2">{panels[6]}</div>}
        </div>
      </div>
    </div>
  );
}
