import { Globe, Moon, Sun } from 'lucide-react';
import { useI18n } from '../../i18n';
import { useChartPrefs } from '../../hooks/useChartPrefs';
import type { Theme } from '../../hooks/useTheme';
import { Card } from '../ui/card';
import { Switch } from '../ui/switch';
import { Tabs, TabsList, TabsTrigger } from '../ui/tabs';
import { SectionHeader, SettingRow } from './shared';

export function AppearanceSection({
  theme,
  onSetTheme,
}: {
  theme: Theme;
  onSetTheme: (theme: Theme) => void;
}) {
  const { lang, setLang, t } = useI18n();
  const { prefs: chartPrefs, setEmaEnabled, setEmaAlpha, updatePrefs } = useChartPrefs();
  return (
    <Card className="divide-y divide-[var(--border-hairline)] overflow-hidden">
      <SectionHeader
        icon={<Globe className="h-3.5 w-3.5 text-[var(--text-muted)]" />}
        title={t.settings.appearanceTitle}
        desc={t.settings.appearanceDesc}
      />

      <SettingRow label={t.settings.themeLabel}>
        <Tabs value={theme} onValueChange={(v) => onSetTheme(v as Theme)}>
          <TabsList aria-label={t.settings.themeLabel}>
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
      </SettingRow>

      <SettingRow label={t.settings.languageLabel}>
        <Tabs value={lang} onValueChange={(v) => setLang(v as 'en' | 'zh-CN')}>
          <TabsList aria-label={t.settings.languageLabel}>
            <TabsTrigger value="en">English</TabsTrigger>
            <TabsTrigger value="zh-CN">中文</TabsTrigger>
          </TabsList>
        </Tabs>
      </SettingRow>

      <SettingRow label={t.settings.metricDecimals} desc={t.settings.metricDecimalsDesc}>
        <Tabs
          value={String(chartPrefs.metricDecimals)}
          onValueChange={(v) => updatePrefs({ metricDecimals: Number(v) })}
        >
          <TabsList aria-label={t.settings.metricDecimals}>
            {[1, 2, 3, 4, 5, 6].map((n) => (
              <TabsTrigger key={n} value={String(n)} className="w-7 px-0 tabular-nums">
                {n}
              </TabsTrigger>
            ))}
          </TabsList>
        </Tabs>
      </SettingRow>

      <SettingRow label={t.settings.stepLabel} desc={t.settings.stepLabelDesc}>
        <Tabs
          value={chartPrefs.stepLabel}
          onValueChange={(v) => updatePrefs({ stepLabel: v === 'Step' ? 'Step' : 'Epoch' })}
        >
          <TabsList aria-label={t.settings.stepLabel}>
            <TabsTrigger value="Epoch">Epoch</TabsTrigger>
            <TabsTrigger value="Step">Step</TabsTrigger>
          </TabsList>
        </Tabs>
      </SettingRow>

      <SettingRow
        grow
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
      </SettingRow>
    </Card>
  );
}
