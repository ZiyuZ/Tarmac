import { useCallback, useEffect, useRef, useState } from 'react';
import { Bell, Check, Cpu, Globe, Info, Minus, Moon, Plus, Sliders, Sun, WifiOff } from 'lucide-react';
import { api } from '../api';
import { useI18n } from '../i18n';
import { cn } from '../lib/utils';
import type { BatchFailurePolicy, NotifyPolicy, SystemSettings } from '../types';
import { useChartPrefs } from '../hooks/useChartPrefs';
import type { Theme } from '../hooks/useTheme';
import { Button } from './ui/button';
import { Card } from './ui/card';
import { Switch } from './ui/switch';
import { Tabs, TabsList, TabsTrigger } from './ui/tabs';
import { Tooltip, TooltipContent, TooltipTrigger } from './ui/tooltip';

interface SettingsViewProps {
  theme: Theme;
  onSetTheme: (theme: Theme) => void;
  connected: boolean;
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

interface UnitNumberInputProps {
  value: number;
  min: number;
  max: number;
  unit: string;
  disabled?: boolean;
  onCommit: (next: number) => void;
}

function UnitNumberInput({ value, min, max, unit, disabled, onCommit }: UnitNumberInputProps) {
  const [draft, setDraft] = useState(String(value));
  const debounceRef = useRef<number | null>(null);

  useEffect(() => {
    setDraft(String(value));
  }, [value]);

  useEffect(() => {
    return () => {
      if (debounceRef.current !== null) window.clearTimeout(debounceRef.current);
    };
  }, []);

  const commit = (raw: string) => {
    if (disabled) return;
    if (debounceRef.current !== null) {
      window.clearTimeout(debounceRef.current);
      debounceRef.current = null;
    }
    const parsed = Number.parseInt(raw, 10);
    if (Number.isNaN(parsed)) {
      setDraft(String(value));
      return;
    }
    const clamped = Math.min(max, Math.max(min, parsed));
    setDraft(String(clamped));
    if (clamped !== value) {
      onCommit(clamped);
    }
  };

  return (
    <div className="flex h-8 w-32 items-center rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-canvas)] px-2.5 focus-within:border-[var(--accent)]">
      <input
        type="number"
        min={min}
        max={max}
        value={draft}
        disabled={disabled}
        onChange={(e) => {
          if (disabled) return;
          const val = e.target.value;
          setDraft(val);
          if (debounceRef.current !== null) window.clearTimeout(debounceRef.current);
          debounceRef.current = window.setTimeout(() => {
            const parsed = Number.parseInt(val, 10);
            if (!Number.isNaN(parsed) && parsed >= min && parsed <= max && parsed !== value) {
              onCommit(parsed);
            }
          }, 500);
        }}
        onBlur={() => commit(draft)}
        onKeyDown={(e) => {
          if (e.key === 'Enter') {
            commit(draft);
            (e.currentTarget as HTMLInputElement).blur();
          }
        }}
        className="w-full bg-transparent text-right font-mono text-xs tabular-nums text-[var(--text-primary)] focus:outline-none [appearance:textfield] [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none"
      />
      <span className="ml-1.5 shrink-0 select-none text-[11px] text-[var(--text-muted)]">
        {unit}
      </span>
    </div>
  );
}

function NumericStepper({
  value,
  min,
  max,
  disabled,
  onChange,
}: {
  value: number;
  min: number;
  max: number;
  disabled?: boolean;
  onChange: (next: number) => void;
}) {
  return (
    <div className="inline-flex h-8 items-center rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-canvas)] p-0.5">
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        disabled={disabled || value <= min}
        onClick={() => onChange(Math.max(min, value - 1))}
        className="h-7 w-7 rounded-md"
      >
        <Minus className="h-3 w-3" />
      </Button>
      <span className="w-8 text-center font-mono text-xs font-medium tabular-nums text-[var(--text-primary)]">
        {value}
      </span>
      <Button
        type="button"
        variant="ghost"
        size="icon-sm"
        disabled={disabled || value >= max}
        onClick={() => onChange(Math.min(max, value + 1))}
        className="h-7 w-7 rounded-md"
      >
        <Plus className="h-3 w-3" />
      </Button>
    </div>
  );
}

export function SettingsView({ theme, onSetTheme, connected }: SettingsViewProps) {
  const { lang, setLang, t } = useI18n();
  const { prefs: chartPrefs, setEmaEnabled, setEmaAlpha } = useChartPrefs();
  const [settings, setSettings] = useState<SystemSettings>(DEFAULT_SETTINGS);
  const [fetchFailed, setFetchFailed] = useState(false);
  const [savedSection, setSavedSection] = useState<SectionKey | null>(null);
  const [error, setError] = useState('');
  const fadeTimerRef = useRef<number | null>(null);
  const hasFetchedRef = useRef(false);

  const backendDisabled = !connected || fetchFailed;

  const fetchSettings = useCallback(() => {
    api
      .getSettings()
      .then((s) => {
        setFetchFailed(false);
        if (s) {
          setSettings((prev) => ({ ...prev, ...s }));
        }
      })
      .catch(() => {
        setFetchFailed(true);
      });
  }, []);

  useEffect(() => {
    if (connected || !hasFetchedRef.current) {
      hasFetchedRef.current = true;
      fetchSettings();
    }
  }, [connected, fetchSettings]);

  useEffect(() => {
    return () => {
      if (fadeTimerRef.current !== null) window.clearTimeout(fadeTimerRef.current);
    };
  }, []);

  const updateSetting = async <K extends keyof SystemSettings>(
    section: SectionKey,
    key: K,
    value: SystemSettings[K],
  ) => {
    if (backendDisabled) return;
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

  const InfoTip = ({ text }: { text: string }) => (
    <Tooltip>
      <TooltipTrigger asChild>
        <button
          type="button"
          className="inline-flex items-center text-[var(--text-muted)] transition-colors hover:text-[var(--text-primary)] cursor-help"
          aria-label={text}
        >
          <Info className="h-3.5 w-3.5" />
        </button>
      </TooltipTrigger>
      <TooltipContent className="max-w-xs whitespace-normal leading-relaxed">
        {text}
      </TooltipContent>
    </Tooltip>
  );

  const onFailureDescription =
    settings.default_on_failure === 'stop_batch'
      ? t.settings.onFailureDesc_stop_batch
      : t.settings.onFailureDesc_continue;

  const notifyOnDescriptionMap: Record<NotifyPolicy, string> = {
    smart: t.settings.notifyOnDesc_smart,
    batch_only: t.settings.notifyOnDesc_batch_only,
    every_job: t.settings.notifyOnDesc_every_job,
    failure_only: t.settings.notifyOnDesc_failure_only,
    none: t.settings.notifyOnDesc_none,
  };

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="min-h-0 flex-1 overflow-y-auto pr-1 pb-4">
        <div className="mx-auto w-full max-w-2xl space-y-4">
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
                <TabsTrigger value="zh-CN">中文</TabsTrigger>
              </TabsList>
            </Tabs>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-4 px-4 py-3.5">
            <div className="min-w-0 flex-1">
              <div className="flex items-center gap-1.5 text-xs font-medium text-[var(--text-primary)]">
                <span>{t.settings.emaSmoothingLabel}</span>
                <InfoTip text={t.settings.emaSmoothingTip} />
              </div>
              <div className="text-[11px] text-[var(--text-muted)]">
                {t.settings.emaSmoothingDesc}
              </div>
            </div>
            <div className="flex items-center gap-3">
              {chartPrefs.emaEnabled && (
                <div className="flex items-center gap-2 rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-canvas)] px-2.5 py-1">
                  <span className="text-[11px] text-[var(--text-muted)]">α</span>
                  <input
                    type="range"
                    min={0.1}
                    max={0.95}
                    step={0.05}
                    value={chartPrefs.emaAlpha}
                    onChange={(e) => setEmaAlpha(Number(e.target.value))}
                    aria-label={t.settings.emaAlphaLabel}
                    className="w-20 accent-[var(--accent)] cursor-pointer"
                  />
                  <span className="w-8 text-right font-mono text-[11px] tabular-nums text-[var(--text-primary)]">
                    {chartPrefs.emaAlpha.toFixed(2)}
                  </span>
                </div>
              )}
              <Switch
                checked={chartPrefs.emaEnabled}
                onCheckedChange={setEmaEnabled}
                aria-label={t.settings.emaSmoothingLabel}
              />
            </div>
          </div>
        </Card>

        {/* Offline Notice + Backend Settings Cards */}
        {backendDisabled && (
          <div className="flex items-center gap-2.5 rounded-lg border border-amber-500/30 bg-amber-500/10 px-4 py-2.5 text-xs text-amber-800 dark:text-amber-300">
            <WifiOff className="h-3.5 w-3.5 shrink-0" />
            <span>{t.settings.offlineNotice}</span>
          </div>
        )}

        <div
          className={cn('space-y-4 transition-opacity', backendDisabled && 'pointer-events-none opacity-60')}
          aria-disabled={backendDisabled}
        >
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
              <div className="flex items-center gap-1.5 text-xs font-medium text-[var(--text-primary)]">
                <span>{t.settings.defaultMaxRetriesLabel}</span>
                <InfoTip text={t.settings.defaultMaxRetriesTip} />
              </div>
              <div className="text-[11px] text-[var(--text-muted)]">
                {t.settings.defaultMaxRetriesDesc}
              </div>
            </div>
            <NumericStepper
              value={settings.default_max_retries}
              min={0}
              max={10}
              disabled={backendDisabled}
              onChange={(v) => updateSetting('scheduling', 'default_max_retries', v)}
            />
          </div>

          <div className="flex flex-wrap items-center justify-between gap-4 px-4 py-3.5">
            <div className="min-w-0 flex-1">
              <div className="text-xs font-medium text-[var(--text-primary)]">
                {t.settings.defaultOnFailureLabel}
              </div>
              <div className="text-[11px] text-[var(--text-muted)]">
                {onFailureDescription}
              </div>
            </div>
            <Tabs
              value={settings.default_on_failure}
              onValueChange={(v) =>
                updateSetting('scheduling', 'default_on_failure', v as BatchFailurePolicy)
              }
            >
              <TabsList>
                <TabsTrigger value="continue" disabled={backendDisabled}>{t.policies.continue}</TabsTrigger>
                <TabsTrigger value="stop_batch" disabled={backendDisabled}>{t.policies.stop_batch}</TabsTrigger>
              </TabsList>
            </Tabs>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-4 px-4 py-3.5">
            <div>
              <div className="flex items-center gap-1.5 text-xs font-medium text-[var(--text-primary)]">
                <span>{t.settings.cancelGraceLabel}</span>
                <InfoTip text={t.settings.cancelGraceTip} />
              </div>
              <div className="text-[11px] text-[var(--text-muted)]">
                {t.settings.cancelGraceDesc}
              </div>
            </div>
            <UnitNumberInput
              value={settings.cancel_grace_seconds}
              min={1}
              max={120}
              unit={t.policies.secUnit}
              disabled={backendDisabled}
              onCommit={(v) => updateSetting('scheduling', 'cancel_grace_seconds', v)}
            />
          </div>

          <div className="flex flex-wrap items-center justify-between gap-4 px-4 py-3.5">
            <div>
              <div className="flex items-center gap-1.5 text-xs font-medium text-[var(--text-primary)]">
                <span>{t.settings.externalBusyLabel}</span>
                <InfoTip text={t.settings.externalBusyTip} />
              </div>
              <div className="text-[11px] text-[var(--text-muted)]">
                {t.settings.externalBusyDesc}
              </div>
            </div>
            <UnitNumberInput
              value={settings.external_gpu_busy_mb}
              min={0}
              max={65536}
              unit="MB"
              disabled={backendDisabled}
              onCommit={(v) => updateSetting('scheduling', 'external_gpu_busy_mb', v)}
            />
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
              <div className="flex items-center gap-1.5 text-xs font-medium text-[var(--text-primary)]">
                <span>{t.settings.sampleIntervalLabel}</span>
                <InfoTip text={t.settings.sampleIntervalTip} />
              </div>
              <div className="text-[11px] text-[var(--text-muted)]">
                {t.settings.sampleIntervalDesc}
              </div>
            </div>
            <Tabs
              value={String(settings.usage_sample_interval_sec)}
              onValueChange={(v) =>
                updateSetting('monitoring', 'usage_sample_interval_sec', Number(v))
              }
            >
              <TabsList className="tabular-nums">
                <TabsTrigger value="5" disabled={backendDisabled}>5s</TabsTrigger>
                <TabsTrigger value="10" disabled={backendDisabled}>10s</TabsTrigger>
                <TabsTrigger value="30" disabled={backendDisabled}>30s</TabsTrigger>
                <TabsTrigger value="60" disabled={backendDisabled}>60s</TabsTrigger>
              </TabsList>
            </Tabs>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-4 px-4 py-3.5">
            <div>
              <div className="flex items-center gap-1.5 text-xs font-medium text-[var(--text-primary)]">
                <span>{t.settings.retentionLabel}</span>
                <InfoTip text={t.settings.retentionTip} />
              </div>
              <div className="text-[11px] text-[var(--text-muted)]">
                {t.settings.retentionDesc}
              </div>
            </div>
            <UnitNumberInput
              value={settings.usage_retention_hours}
              min={1}
              max={720}
              unit={t.policies.hourUnit}
              disabled={backendDisabled}
              onCommit={(v) => updateSetting('monitoring', 'usage_retention_hours', v)}
            />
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
            <div className="min-w-0 flex-1">
              <div className="text-xs font-medium text-[var(--text-primary)]">
                {t.settings.defaultNotifyOnLabel}
              </div>
              <div className="text-[11px] text-[var(--text-muted)]">
                {notifyOnDescriptionMap[settings.default_notify_on]}
              </div>
            </div>
            <Tabs
              value={settings.default_notify_on}
              onValueChange={(v) =>
                updateSetting('notifications', 'default_notify_on', v as NotifyPolicy)
              }
            >
              <TabsList className="h-auto min-h-8 flex-wrap">
                <TabsTrigger value="smart" className="py-1.5" disabled={backendDisabled}>
                  {t.policies.smart}
                </TabsTrigger>
                <TabsTrigger value="batch_only" className="py-1.5" disabled={backendDisabled}>
                  {t.policies.batch_only}
                </TabsTrigger>
                <TabsTrigger value="every_job" className="py-1.5" disabled={backendDisabled}>
                  {t.policies.every_job}
                </TabsTrigger>
                <TabsTrigger value="failure_only" className="py-1.5" disabled={backendDisabled}>
                  {t.policies.failure_only}
                </TabsTrigger>
                <TabsTrigger value="none" className="py-1.5" disabled={backendDisabled}>
                  {t.policies.none}
                </TabsTrigger>
              </TabsList>
            </Tabs>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-4 px-4 py-3.5">
            <div>
              <div className="flex items-center gap-1.5 text-xs font-medium text-[var(--text-primary)]">
                <span>{t.settings.debounceLabel}</span>
                <InfoTip text={t.settings.debounceTip} />
              </div>
              <div className="text-[11px] text-[var(--text-muted)]">
                {t.settings.debounceDesc}
              </div>
            </div>
            <UnitNumberInput
              value={settings.default_notify_debounce_sec}
              min={0}
              max={600}
              unit={t.policies.secUnit}
              disabled={backendDisabled}
              onCommit={(v) => updateSetting('notifications', 'default_notify_debounce_sec', v)}
            />
          </div>

          <div className="flex flex-wrap items-center justify-between gap-4 px-4 py-3.5">
            <div>
              <div className="flex items-center gap-1.5 text-xs font-medium text-[var(--text-primary)]">
                <span>{t.settings.artifactLimitLabel}</span>
                <InfoTip text={t.settings.artifactLimitTip} />
              </div>
              <div className="text-[11px] text-[var(--text-muted)]">
                {t.settings.artifactLimitDesc}
              </div>
            </div>
            <UnitNumberInput
              value={settings.artifact_max_mb}
              min={1}
              max={2048}
              unit="MB"
              disabled={backendDisabled}
              onCommit={(v) => updateSetting('notifications', 'artifact_max_mb', v)}
            />
          </div>
        </Card>
        </div>
        </div>
      </div>
    </div>
  );
}
