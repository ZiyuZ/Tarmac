import { useEffect, useState } from 'react';
import { Globe, Moon, Sun, ChartSpline } from 'lucide-react';
import { useI18n } from '../../i18n';
import { useChartPrefs } from '../../hooks/useChartPrefs';
import type { Theme } from '../../hooks/useTheme';
import { Card } from '../ui/card';
import { Switch } from '../ui/switch';
import { Tabs, TabsList, TabsTrigger } from '../ui/tabs';
import { useSystemSettings, type SectionKey } from '../../hooks/useSystemSettings';
import type { UISettings } from '../../types';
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
  const { prefs: chartPrefs, updatePrefs } = useChartPrefs();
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

      <SettingRow label={t.settings.metricDecimals} desc={t.settings.metricDecimalsDesc}>
        <Tabs
          value={String(chartPrefs.metricDecimals)}
          onValueChange={(v) => updatePrefs({ metricDecimals: Number(v) })}
        >
          <TabsList aria-label={t.settings.metricDecimals}>
            {[1, 2, 3, 4, 5, 6].map((n) => (
              <TabsTrigger
                disabled={disabled}
                key={n}
                value={String(n)}
                className="w-7 px-0 tabular-nums"
              >
                {n}
              </TabsTrigger>
            ))}
          </TabsList>
        </Tabs>
      </SettingRow>

      <SettingRow
        label={t.settings.emaSmoothingLabel}
        tip={t.settings.emaSmoothingTip}
        desc={t.settings.emaSmoothingDesc}
      >
        <div className="flex items-center gap-3">
          {chartPrefs.emaEnabled && (
            <div className="flex items-center gap-2 rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-canvas)] px-2.5 py-1">
              <span className="text-[11px] text-[var(--text-muted)]">α</span>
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
