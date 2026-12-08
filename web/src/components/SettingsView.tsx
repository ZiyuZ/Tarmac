import { useEffect, useRef, useState } from 'react';
import { Bell, Check, Cpu, Globe, Moon, Sliders, Sun } from 'lucide-react';
import { api } from '../api';
import { useI18n } from '../i18n';
import type { BatchFailurePolicy, NotifyPolicy, SystemSettings } from '../types';
import type { Theme } from '../hooks/useTheme';
import { Card } from './ui/card';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from './ui/select';
import { Tabs, TabsList, TabsTrigger } from './ui/tabs';

interface SettingsViewProps {
  theme: Theme;
  onSetTheme: (theme: Theme) => void;
}

const DEFAULT_SETTINGS: SystemSettings = {
  usage_sample_interval_sec: 10,
  usage_retention_hours: 72,
  default_max_retries: 1,
  default_on_failure: 'continue',
  cancel_grace_seconds: 5,
  external_gpu_busy_mb: 1024,
  default_notify_on: 'smart',
  default_notify_debounce_sec: 30,
  artifact_max_mb: 100,
};

type SectionKey = 'scheduling' | 'monitoring' | 'notifications';

export function SettingsView({ theme, onSetTheme }: SettingsViewProps) {
  const { lang, setLang, t } = useI18n();
  const [settings, setSettings] = useState<SystemSettings>(DEFAULT_SETTINGS);
  const [savedSection, setSavedSection] = useState<SectionKey | null>(null);
  const [error, setError] = useState('');
  const fadeTimerRef = useRef<number | null>(null);

  useEffect(() => {
    api
      .getSettings()
      .then((s) => {
        if (s) {
          setSettings((prev) => ({ ...prev, ...s }));
        }
      })
      .catch(() => {
        // Keep defaults if backend hasn't persisted custom settings yet
      });
    return () => {
      if (fadeTimerRef.current !== null) window.clearTimeout(fadeTimerRef.current);
    };
  }, []);

  const updateSetting = async <K extends keyof SystemSettings>(
    section: SectionKey,
    key: K,
    value: SystemSettings[K],
  ) => {
    const next = { ...settings, [key]: value };
    setSettings(next);
    setError('');
    try {
      const updated = await api.updateSettings(next);
      if (updated) {
        setSettings((prev) => ({ ...prev, ...updated }));
      }
      setSavedSection(section);
      if (fadeTimerRef.current !== null) window.clearTimeout(fadeTimerRef.current);
      fadeTimerRef.current = window.setTimeout(() => setSavedSection(null), 1800);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save settings');
    }
  };

  const SavedPill = ({ section }: { section: SectionKey }) =>
    savedSection === section ? (
      <span className="inline-flex items-center gap-1 rounded-full bg-emerald-500/10 px-2 py-0.5 text-[11px] font-medium text-emerald-700 transition-opacity dark:text-emerald-300">
        <Check className="h-3 w-3" />
        {t.settings.saved}
      </span>
    ) : null;

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="min-h-0 flex-1 space-y-4 overflow-y-auto pr-1 pb-4">
        {error && (
          <div className="rounded-lg border border-rose-500/30 bg-rose-500/10 px-4 py-2.5 text-xs text-rose-600 dark:text-rose-300">
            {error}
          </div>
        )}

        {/* 1. Appearance & Language */}
        <Card className="divide-y divide-[var(--border-hairline)] overflow-hidden">
          <div className="flex items-center gap-2 bg-[var(--bg-subtle)]/40 px-4 py-3">
            <Globe className="h-3.5 w-3.5 text-[var(--text-muted)]" />
            <div>
              <h3 className="text-xs font-semibold text-[var(--text-primary)]">
                {t.settings.appearanceTitle}
              </h3>
              <p className="text-[11px] text-[var(--text-muted)]">
                {t.settings.appearanceDesc}
              </p>
            </div>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-4 px-4 py-3.5">
            <div>
              <div className="text-xs font-medium text-[var(--text-primary)]">
                {t.settings.themeLabel}
              </div>
              <div className="text-[11px] text-[var(--text-muted)]">{t.settings.themeDesc}</div>
            </div>
            <Tabs value={theme} onValueChange={(v) => onSetTheme(v as Theme)}>
              <TabsList>
                <TabsTrigger value="light">
                  <Sun className="h-3 w-3" />
                  {t.settings.light}
                </TabsTrigger>
                <TabsTrigger value="dark">
                  <Moon className="h-3 w-3" />
                  {t.settings.dark}
                </TabsTrigger>
              </TabsList>
            </Tabs>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-4 px-4 py-3.5">
            <div>
              <div className="text-xs font-medium text-[var(--text-primary)]">
                {t.settings.languageLabel}
              </div>
              <div className="text-[11px] text-[var(--text-muted)]">{t.settings.languageDesc}</div>
            </div>
            <Tabs value={lang} onValueChange={(v) => setLang(v as 'en' | 'zh-CN')}>
              <TabsList>
                <TabsTrigger value="en">English</TabsTrigger>
                <TabsTrigger value="zh-CN">简体中文</TabsTrigger>
              </TabsList>
            </Tabs>
          </div>
        </Card>

        {/* 2. Scheduling & Execution */}
        <Card className="divide-y divide-[var(--border-hairline)] overflow-hidden">
          <div className="flex items-center justify-between gap-3 bg-[var(--bg-subtle)]/40 px-4 py-3">
            <div className="flex items-center gap-2">
              <Cpu className="h-3.5 w-3.5 text-[var(--text-muted)]" />
              <div>
                <h3 className="text-xs font-semibold text-[var(--text-primary)]">
                  {t.settings.schedulingTitle}
                </h3>
                <p className="text-[11px] text-[var(--text-muted)]">
                  {t.settings.schedulingDesc}
                </p>
              </div>
            </div>
            <SavedPill section="scheduling" />
          </div>

          <div className="flex flex-wrap items-center justify-between gap-4 px-4 py-3.5">
            <div>
              <div className="text-xs font-medium text-[var(--text-primary)]">
                {t.settings.defaultMaxRetriesLabel}
              </div>
              <div className="text-[11px] text-[var(--text-muted)]">
                {t.settings.defaultMaxRetriesDesc}
              </div>
            </div>
            <Select
              value={String(settings.default_max_retries)}
              onValueChange={(v) => updateSetting('scheduling', 'default_max_retries', Number(v))}
            >
              <SelectTrigger className="w-32">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="0">0</SelectItem>
                <SelectItem value="1">1</SelectItem>
                <SelectItem value="2">2</SelectItem>
                <SelectItem value="3">3</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-4 px-4 py-3.5">
            <div>
              <div className="text-xs font-medium text-[var(--text-primary)]">
                {t.settings.defaultOnFailureLabel}
              </div>
              <div className="text-[11px] text-[var(--text-muted)]">
                {t.settings.defaultOnFailureDesc}
              </div>
            </div>
            <Select
              value={settings.default_on_failure}
              onValueChange={(v) =>
                updateSetting('scheduling', 'default_on_failure', v as BatchFailurePolicy)
              }
            >
              <SelectTrigger className="w-32">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="continue">continue</SelectItem>
                <SelectItem value="stop_batch">stop_batch</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-4 px-4 py-3.5">
            <div>
              <div className="text-xs font-medium text-[var(--text-primary)]">
                {t.settings.cancelGraceLabel}
              </div>
              <div className="text-[11px] text-[var(--text-muted)]">
                {t.settings.cancelGraceDesc}
              </div>
            </div>
            <Select
              value={String(settings.cancel_grace_seconds)}
              onValueChange={(v) => updateSetting('scheduling', 'cancel_grace_seconds', Number(v))}
            >
              <SelectTrigger className="w-32">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="3">3s</SelectItem>
                <SelectItem value="5">5s</SelectItem>
                <SelectItem value="10">10s</SelectItem>
                <SelectItem value="30">30s</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-4 px-4 py-3.5">
            <div>
              <div className="text-xs font-medium text-[var(--text-primary)]">
                {t.settings.externalBusyLabel}
              </div>
              <div className="text-[11px] text-[var(--text-muted)]">
                {t.settings.externalBusyDesc}
              </div>
            </div>
            <Select
              value={String(settings.external_gpu_busy_mb)}
              onValueChange={(v) => updateSetting('scheduling', 'external_gpu_busy_mb', Number(v))}
            >
              <SelectTrigger className="w-32">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="512">512 MB</SelectItem>
                <SelectItem value="1024">1024 MB</SelectItem>
                <SelectItem value="2048">2048 MB</SelectItem>
              </SelectContent>
            </Select>
          </div>
        </Card>

        {/* 3. Monitoring & Retention */}
        <Card className="divide-y divide-[var(--border-hairline)] overflow-hidden">
          <div className="flex items-center justify-between gap-3 bg-[var(--bg-subtle)]/40 px-4 py-3">
            <div className="flex items-center gap-2">
              <Sliders className="h-3.5 w-3.5 text-[var(--text-muted)]" />
              <div>
                <h3 className="text-xs font-semibold text-[var(--text-primary)]">
                  {t.settings.monitoringTitle}
                </h3>
                <p className="text-[11px] text-[var(--text-muted)]">
                  {t.settings.monitoringDesc}
                </p>
              </div>
            </div>
            <SavedPill section="monitoring" />
          </div>

          <div className="flex flex-wrap items-center justify-between gap-4 px-4 py-3.5">
            <div>
              <div className="text-xs font-medium text-[var(--text-primary)]">
                {t.settings.sampleIntervalLabel}
              </div>
              <div className="text-[11px] text-[var(--text-muted)]">
                {t.settings.sampleIntervalDesc}
              </div>
            </div>
            <Select
              value={String(settings.usage_sample_interval_sec)}
              onValueChange={(v) =>
                updateSetting('monitoring', 'usage_sample_interval_sec', Number(v))
              }
            >
              <SelectTrigger className="w-32">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="5">5s</SelectItem>
                <SelectItem value="10">10s</SelectItem>
                <SelectItem value="30">30s</SelectItem>
                <SelectItem value="60">60s</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-4 px-4 py-3.5">
            <div>
              <div className="text-xs font-medium text-[var(--text-primary)]">
                {t.settings.retentionLabel}
              </div>
              <div className="text-[11px] text-[var(--text-muted)]">
                {t.settings.retentionDesc}
              </div>
            </div>
            <Select
              value={String(settings.usage_retention_hours)}
              onValueChange={(v) =>
                updateSetting('monitoring', 'usage_retention_hours', Number(v))
              }
            >
              <SelectTrigger className="w-32">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="24">24h</SelectItem>
                <SelectItem value="72">72h</SelectItem>
                <SelectItem value="168">168h</SelectItem>
              </SelectContent>
            </Select>
          </div>
        </Card>

        {/* 4. Notifications & Artifacts */}
        <Card className="divide-y divide-[var(--border-hairline)] overflow-hidden">
          <div className="flex items-center justify-between gap-3 bg-[var(--bg-subtle)]/40 px-4 py-3">
            <div className="flex items-center gap-2">
              <Bell className="h-3.5 w-3.5 text-[var(--text-muted)]" />
              <div>
                <h3 className="text-xs font-semibold text-[var(--text-primary)]">
                  {t.settings.notificationsTitle}
                </h3>
                <p className="text-[11px] text-[var(--text-muted)]">
                  {t.settings.notificationsDesc}
                </p>
              </div>
            </div>
            <SavedPill section="notifications" />
          </div>

          <div className="flex flex-wrap items-center justify-between gap-4 px-4 py-3.5">
            <div>
              <div className="text-xs font-medium text-[var(--text-primary)]">
                {t.settings.defaultNotifyOnLabel}
              </div>
              <div className="text-[11px] text-[var(--text-muted)]">
                {t.settings.defaultNotifyOnDesc}
              </div>
            </div>
            <Select
              value={settings.default_notify_on}
              onValueChange={(v) =>
                updateSetting('notifications', 'default_notify_on', v as NotifyPolicy)
              }
            >
              <SelectTrigger className="w-32">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="smart">smart</SelectItem>
                <SelectItem value="batch_only">batch_only</SelectItem>
                <SelectItem value="every_job">every_job</SelectItem>
                <SelectItem value="failure_only">failure_only</SelectItem>
                <SelectItem value="none">none</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-4 px-4 py-3.5">
            <div>
              <div className="text-xs font-medium text-[var(--text-primary)]">
                {t.settings.debounceLabel}
              </div>
              <div className="text-[11px] text-[var(--text-muted)]">
                {t.settings.debounceDesc}
              </div>
            </div>
            <Select
              value={String(settings.default_notify_debounce_sec)}
              onValueChange={(v) =>
                updateSetting('notifications', 'default_notify_debounce_sec', Number(v))
              }
            >
              <SelectTrigger className="w-32">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="0">0s</SelectItem>
                <SelectItem value="15">15s</SelectItem>
                <SelectItem value="30">30s</SelectItem>
                <SelectItem value="60">60s</SelectItem>
              </SelectContent>
            </Select>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-4 px-4 py-3.5">
            <div>
              <div className="text-xs font-medium text-[var(--text-primary)]">
                {t.settings.artifactLimitLabel}
              </div>
              <div className="text-[11px] text-[var(--text-muted)]">
                {t.settings.artifactLimitDesc}
              </div>
            </div>
            <Select
              value={String(settings.artifact_max_mb)}
              onValueChange={(v) =>
                updateSetting('notifications', 'artifact_max_mb', Number(v))
              }
            >
              <SelectTrigger className="w-32">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="50">50 MB</SelectItem>
                <SelectItem value="100">100 MB</SelectItem>
                <SelectItem value="200">200 MB</SelectItem>
                <SelectItem value="500">500 MB</SelectItem>
              </SelectContent>
            </Select>
          </div>
        </Card>
      </div>
    </div>
  );
}
