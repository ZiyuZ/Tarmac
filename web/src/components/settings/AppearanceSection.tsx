import { Globe, Moon, Sun } from 'lucide-react';
import { useI18n } from '../../i18n';
import { useChartPrefs } from '../../hooks/useChartPrefs';
import type { Theme } from '../../hooks/useTheme';
import { Card } from '../ui/card';
import { Switch } from '../ui/switch';
import { Tabs, TabsList, TabsTrigger } from '../ui/tabs';
import { InfoTip, SectionHeader } from './shared';

export function AppearanceSection({
  theme,
  onSetTheme,
}: {
  theme: Theme;
  onSetTheme: (theme: Theme) => void;
}) {
  const { lang, setLang, t } = useI18n();
  const { prefs: chartPrefs, setEmaEnabled, setEmaAlpha } = useChartPrefs();
  return (
    <Card className="divide-y divide-[var(--border-hairline)] overflow-hidden">
      <SectionHeader
        icon={<Globe className="h-3.5 w-3.5 text-[var(--text-muted)]" />}
        title={t.settings.appearanceTitle}
        desc={t.settings.appearanceDesc}
      />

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
          <div className="text-[11px] text-[var(--text-muted)]">{t.settings.emaSmoothingDesc}</div>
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
  );
}
