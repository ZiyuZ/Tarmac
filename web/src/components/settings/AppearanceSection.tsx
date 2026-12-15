import { useEffect, useState } from 'react';
import { Globe, Moon, Sun, ChartSpline } from 'lucide-react';
import { useI18n } from '../../i18n';
import { useChartPrefs } from '../../hooks/useChartPrefs';
import type { Theme } from '../../hooks/useTheme';
import { Card } from '../ui/card';
import { NumericStepper } from './inputs';
import { Switch } from '../ui/switch';
import { Tabs, TabsList, TabsTrigger } from '../ui/tabs';
import { useSystemSettings, type SectionKey } from '../../hooks/useSystemSettings';
import { palettes, type UISettings } from '../../types';
import { SectionHeader, SettingRow, SavedPill } from './shared';

interface Controls {
  disabled: boolean;
  saved: SectionKey | null;
}

export function AppearanceSection({
  saved,
  disabled,
  theme,
  onSetTheme,
}: Controls & {
  theme: Theme;
  onSetTheme: (theme: Theme) => void;
}) {
  const { t } = useI18n();
  const { settings, updateUI } = useSystemSettings();
  return (
    <Card className="divide-y divide-[var(--border-hairline)] overflow-hidden">
      <SectionHeader
        icon={<Globe className="h-3.5 w-3.5 text-[var(--text-muted)]" />}
        title={t.settings.appearanceTitle}
        right={<SavedPill section="appearance" saved={saved} />}
      />

      <SettingRow label={t.settings.themeLabel}>
        <Tabs value={theme} onValueChange={(v) => onSetTheme(v as Theme)}>
          <TabsList aria-label={t.settings.themeLabel}>
            <TabsTrigger className="px-2" disabled={disabled} value="light">
              <Sun className="h-3 w-3" />
              {t.settings.light}
            </TabsTrigger>
            <TabsTrigger className="px-2" disabled={disabled} value="dark">
              <Moon className="h-3 w-3" />
              {t.settings.dark}
            </TabsTrigger>
          </TabsList>
        </Tabs>
      </SettingRow>

      <fieldset disabled={disabled} className="min-w-0 px-3.5 py-2.5">
        <legend className="sr-only">{t.settings.palette}</legend>
        <div className="grid grid-cols-3 gap-2">
          {(Object.keys(palettes) as UISettings['palette'][]).map((id) => (
            <label key={id} className="min-w-0 cursor-pointer has-disabled:cursor-not-allowed has-disabled:opacity-50">
              <input
                type="radio"
                name="palette"
                className="peer sr-only"
                value={id}
                checked={id === settings?.ui.palette}
                onChange={() => updateUI({ palette: id }, 'appearance')}
              />
              <span className="flex h-full flex-col rounded-lg border border-[var(--border-strong)] p-0.5 text-center text-[11px] font-medium text-[var(--text-secondary)] hover:bg-[var(--bg-hover)] peer-checked:border-[var(--accent)] peer-checked:bg-[var(--accent-soft)] peer-checked:text-[var(--accent)] peer-focus-visible:outline-2 peer-focus-visible:outline-offset-2 peer-focus-visible:outline-[var(--accent)]">
                <span data-palette={palettes[id][theme]} aria-hidden="true" className="flex h-8 items-center gap-1.5 rounded-md bg-[var(--bg-canvas)] px-2">
                  <span className="text-xs font-semibold text-[var(--text-primary)]">Aa</span>
                  <span className="ml-auto size-2 rounded-full bg-[var(--accent)]" />
                  <span className="size-2 rounded-full bg-[var(--log-number)]" />
                  <span className="size-2 rounded-full bg-[var(--log-literal)]" />
                </span>
                <span className="my-auto py-1">{t.settings.palettes[palettes[id][theme]]}</span>
              </span>
            </label>
          ))}
        </div>
      </fieldset>

      <SettingRow label={t.settings.languageLabel}>
        <Tabs
          value={settings?.ui.lang}
          onValueChange={(v) => updateUI({ lang: v as UISettings['lang'] }, 'appearance')}
        >
          <TabsList aria-label={t.settings.languageLabel}>
            <TabsTrigger className="px-2" disabled={disabled} value="auto">
              {t.settings.autoLang}
            </TabsTrigger>
            <TabsTrigger className="px-2" disabled={disabled} value="en">
              English
            </TabsTrigger>
            <TabsTrigger className="px-2" disabled={disabled} value="zh-CN">
              中文
            </TabsTrigger>
          </TabsList>
        </Tabs>
      </SettingRow>
    </Card>
  );
}

export function ChartSection({ saved, disabled }: Controls) {
  const { t } = useI18n();
  const { settings, updateSetting } = useSystemSettings();
  const { prefs: chartPrefs, updatePrefs } = useChartPrefs();
  const digits = settings?.report_significant_digits;
  const [lastDigits, setLastDigits] = useState(digits || 6);
  useEffect(() => {
    if (digits) setLastDigits(digits);
  }, [digits]);
  const [alpha, setAlpha] = useState(chartPrefs.emaAlpha);
  useEffect(() => setAlpha(chartPrefs.emaAlpha), [chartPrefs.emaAlpha]);
  const commitAlpha = (value: number) => {
    if (value !== chartPrefs.emaAlpha) updatePrefs({ emaAlpha: value });
  };
  return (
    <Card className="divide-y divide-[var(--border-hairline)] overflow-hidden">
      <SectionHeader
        icon={<ChartSpline className="size-3.5" />}
        title={t.settings.chartsTitle}
        right={<SavedPill section="charts" saved={saved} />}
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
              onChange={(e) => updateSetting('charts', 'report_significant_digits', e.target.checked ? 0 : lastDigits)}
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
            onChange={(v) => updateSetting('charts', 'report_significant_digits', v)}
          />
        </div>
      </SettingRow>

      <SettingRow label={t.settings.metricDecimals} desc={t.settings.metricDecimalsDesc}>
        <NumericStepper
          label={t.settings.metricDecimals}
          disabled={disabled}
          min={1}
          max={6}
          value={chartPrefs.metricDecimals}
          onChange={(v) => updatePrefs({ metricDecimals: v })}
        />
      </SettingRow>

      <SettingRow
        label={t.settings.emaSmoothingLabel}
        tip={t.settings.emaSmoothingTip}
      >
        <div className="flex items-center gap-3">
          {chartPrefs.emaEnabled && (
            <div className="flex items-center gap-2 rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-canvas)] px-2.5 py-1">
              <input
                type="range"
                min={0.1}
                max={0.95}
                step={0.05}
                disabled={disabled}
                value={alpha}
                onChange={(e) => setAlpha(e.target.valueAsNumber)}
                onPointerUp={(e) => commitAlpha(e.currentTarget.valueAsNumber)}
                onKeyUp={(e) => commitAlpha(e.currentTarget.valueAsNumber)}
                onPointerCancel={() => setAlpha(chartPrefs.emaAlpha)}
                aria-label={t.settings.emaAlphaLabel}
                className="w-20 accent-[var(--accent)] cursor-pointer"
              />
              <span className="w-8 text-right font-mono text-[11px] tabular-nums text-[var(--text-primary)]">
                {alpha.toFixed(2)}
              </span>
            </div>
          )}
          <Switch
            checked={chartPrefs.emaEnabled}
            disabled={disabled}
            onCheckedChange={(emaEnabled) => updatePrefs({ emaEnabled })}
            aria-label={t.settings.emaSmoothingLabel}
          />
        </div>
      </SettingRow>
    </Card>
  );
}
