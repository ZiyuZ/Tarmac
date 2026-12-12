import { lazy, Suspense } from 'react';
import { useI18n } from '../../i18n';
import { api } from '../../api';
import type { Job, JobMetric, ReportMetadata } from '../../types';
import type { ChartPrefs } from '../../hooks/useChartPrefs';
import { formatMetric } from '../../utils';
import { Alert } from '../ui/alert';
import { LoadingState } from '../ui/loading-state';

const MetricsPlot = lazy(() => import('../MetricsPlot').then((m) => ({ default: m.MetricsPlot })));

interface MetricsPanelProps {
  metricSlot: HTMLDivElement | null;
  loading: boolean;
  error: string;
  metadata: ReportMetadata;
  curveMetrics: JobMetric[];
  job: Job;
  summaries: { phase: 'test' | 'summary'; entries: [string, number][] }[];
  updatePrefs: (patch: Partial<ChartPrefs>) => void;
  prefs: ChartPrefs;
}

export function MetricsPanel({
  metricSlot,
  loading,
  error,
  metadata: { config, conclusion },
  curveMetrics,
  summaries,
  job,
  updatePrefs,
  prefs,
}: MetricsPanelProps) {
  const { t } = useI18n();
  const project = job.work_dir || job.batch_id;
  const showPlot =
    curveMetrics.length > 0 || (!summaries.length && !error && !config && !conclusion);
  const placeholder = (
    <LoadingState variant={prefs.metricsView === 'table' ? 'rows' : 'chart'} className="h-64" />
  );
  return (
    <div className="min-h-0 flex-1 space-y-3 overflow-y-auto pr-1">
      {error && <Alert tone="danger">{error}</Alert>}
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
      {conclusion && (
        <section className="rounded-xl border border-[var(--border-hairline)] bg-[var(--bg-subtle)]/40 px-4 py-3">
          <h4 className="text-[11px] font-medium text-[var(--text-muted)]">
            {t.metrics.conclusion}
          </h4>
          <p className="mt-1 whitespace-pre-wrap text-sm leading-relaxed [overflow-wrap:anywhere]">
            {conclusion}
          </p>
        </section>
      )}
      {config && (
        <details className="rounded-xl border border-[var(--border-hairline)] px-4 py-2.5 text-xs">
          <summary className="cursor-pointer font-medium">
            {t.metrics.config} · {Object.keys(config).length}
          </summary>
          <pre className="mt-2 max-h-64 overflow-auto text-[var(--text-secondary)]">
            {JSON.stringify(config, null, 2)}
          </pre>
        </details>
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
      {loading
        ? placeholder
        : showPlot && (
            <Suspense fallback={placeholder}>
              <MetricsPlot
                key={project}
                metricSlot={metricSlot}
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
