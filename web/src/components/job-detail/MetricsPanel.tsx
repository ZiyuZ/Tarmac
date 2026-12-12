import { lazy, Suspense } from 'react';
import { useI18n } from '../../i18n';
import { api } from '../../api';
import type { Job, JobMetric } from '../../types';
import type { ChartPrefs } from '../../hooks/useChartPrefs';
import { formatMetric } from '../../utils';

const MetricsPlot = lazy(() => import('../MetricsPlot').then((m) => ({ default: m.MetricsPlot })));

interface MetricsPanelProps {
  curveMetrics: JobMetric[];
  job: Job;
  summaries: { phase: 'test' | 'summary'; entries: [string, number][] }[];
  updatePrefs: (patch: Partial<ChartPrefs>) => void;
  prefs: ChartPrefs;
}

export function MetricsPanel({
  curveMetrics,
  summaries,
  job,
  updatePrefs,
  prefs,
}: MetricsPanelProps) {
  const { t } = useI18n();
  const project = job.work_dir || job.batch_id;
  return (
    <div className="min-h-0 flex-1 space-y-3 overflow-y-auto pr-1">
      {job.attempt > 1 && (
        <div className="flex flex-wrap items-center justify-between gap-1 text-xs text-[var(--text-muted)]">
          <span>
            {t.metrics.currentAttempt} #{job.attempt}
          </span>
          <a
            className="text-[var(--accent)] hover:underline"
            href={api.jobMetricHistoryUrl(job.id)}
            download={job.id + '-metrics.json'}
          >
            {t.metrics.downloadHistory}
          </a>
        </div>
      )}
      {summaries.map(({ phase, entries }) => (
        <div
          key={phase}
          className="rounded-xl border border-[var(--border-hairline)] bg-[var(--bg-subtle)]/40 px-4 py-3"
        >
          <div className="mb-2 text-[11px] font-semibold uppercase tracking-wider text-[var(--text-muted)]">
            {t.metrics[phase]}
          </div>
          <div className="flex flex-wrap gap-x-6 gap-y-2">
            {entries.map(([key, val]) => (
              <div key={key} className="min-w-[80px]">
                <div className="font-mono text-[10px] text-[var(--text-muted)]">{key}</div>
                <div
                  title={String(val)}
                  className="font-mono text-sm font-semibold tabular-nums text-[var(--text-primary)]"
                >
                  {formatMetric(val, prefs.metricDecimals)}
                </div>
              </div>
            ))}
          </div>
        </div>
      ))}
      {(curveMetrics.length > 0 || !summaries.length) && (
        <Suspense fallback={<span role="status">{t.app.loading}</span>}>
          <MetricsPlot
            key={project}
            project={project}
            metrics={curveMetrics}
            updatePrefs={updatePrefs}
            prefs={prefs}
          />
        </Suspense>
      )}
    </div>
  );
}
