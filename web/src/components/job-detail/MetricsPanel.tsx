import { Hint } from '../ui/tooltip';
import { MetricSearch, NoMatchingMetrics } from '../MetricSearch';
import { metricMatcher } from '../analytics/metrics';
import { lazy, Suspense, useMemo, useState } from 'react';
import { useI18n } from '../../i18n';
import { api } from '../../api';
import type { Job, JobMetric, ReportMetadata } from '../../types';
import type { ChartPrefs } from '../../hooks/useChartPrefs';
import { formatMetric } from '../../utils';
import { Button } from '../ui/button';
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
  const [query, setQuery] = useState('');
  const matches = useMemo(() => metricMatcher(query), [query]);
  const results = matches
    ? summaries.map(({ phase, entries }) => ({
        phase,
        entries: entries.filter(([key]) => matches({ phase, key })),
      })).filter(({ entries }) => entries.length)
    : summaries;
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
          <Button variant="ghost" size="xs" asChild>
            <a href={api.jobMetricHistoryUrl(job.id)} download={job.id + '-metrics.json'}>
              {t.metrics.downloadHistory}
            </a>
          </Button>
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
      {(curveMetrics.length > 0 || summaries.length > 0 || query) && (
        <MetricSearch value={query} onChange={setQuery} />
      )}
      {matches && !loading && !results.length && !showPlot && <NoMatchingMetrics />}
      {results.map(({ phase, entries }) => (
        <div
          key={phase}
          className="rounded-xl border border-[var(--border-hairline)] bg-[var(--bg-subtle)]/40 px-4 py-3"
        >
          <div className="mb-2 text-[11px] font-semibold uppercase tracking-wider text-[var(--text-muted)]">
            {t.metrics[phase]}
          </div>
          <div className="flex flex-wrap gap-x-6 gap-y-2">
            {entries.map(([key, val]) => {
              const display = formatMetric(val, prefs.metricDecimals, key);
              return (
                <div key={key} className="min-w-[80px]">
                  <div className="font-mono text-[10px] text-[var(--text-muted)]">{key}</div>
                  <Hint text={Number(display) !== val ? String(val) : undefined}>
                    <div className="font-mono text-sm font-semibold tabular-nums text-[var(--text-primary)]">
                      {display}
                    </div>
                  </Hint>
                </div>
              );
            })}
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
                matches={matches}
                hasSummary={results.length > 0}
                metrics={curveMetrics}
                updatePrefs={updatePrefs}
                prefs={prefs}
              />
            </Suspense>
          )}
    </div>
  );
}
