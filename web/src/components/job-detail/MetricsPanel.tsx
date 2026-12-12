import { lazy, Suspense } from 'react';
import { useI18n } from '../../i18n';
import type { JobMetric } from '../../types';
import type { ChartPrefs } from '../../hooks/useChartPrefs';
import { formatMetric } from '../../utils';

const MetricsPlot = lazy(() => import('../MetricsPlot').then((m) => ({ default: m.MetricsPlot })));

interface MetricsPanelProps {
  curveMetrics: JobMetric[];
  testSummaryEntries: [string, number][];
  updatePrefs: (patch: Partial<ChartPrefs>) => void;
  prefs: ChartPrefs;
}

export function MetricsPanel({
  curveMetrics,
  testSummaryEntries,
  updatePrefs,
  prefs,
}: MetricsPanelProps) {
  const { t } = useI18n();
  return (
    <div className="min-h-0 flex-1 space-y-3 overflow-y-auto pr-1">
      {testSummaryEntries.length > 0 && (
        <div className="rounded-xl border border-[var(--border-hairline)] bg-[var(--bg-subtle)]/40 px-4 py-3">
          <div className="mb-2 text-[11px] font-semibold uppercase tracking-wider text-[var(--text-muted)]">
            {t.metrics.testSummary}
          </div>
          <div className="flex flex-wrap gap-x-6 gap-y-2">
            {testSummaryEntries.map(([key, val]) => (
              <div key={key} className="min-w-[80px]">
                <div className="font-mono text-[10px] text-[var(--text-muted)]">{key}</div>
                <div className="font-mono text-sm font-semibold tabular-nums text-[var(--text-primary)]">
                  {formatMetric(val, prefs.metricDecimals)}
                </div>
              </div>
            ))}
          </div>
        </div>
      )}
      <Suspense fallback={<span role="status">{t.app.loading}</span>}>
        <MetricsPlot metrics={curveMetrics} updatePrefs={updatePrefs} prefs={prefs} />
      </Suspense>
    </div>
  );
}
