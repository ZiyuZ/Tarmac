import { useEffect, useMemo, useRef, useState } from 'react';
import * as Plot from '@observablehq/plot';
import { ChevronLeft, ChevronRight, Download, RefreshCw } from 'lucide-react';
import { api } from '../../api';
import { useI18n } from '../../i18n';
import type { BatchMetricsSummary, JobMetric } from '../../types';
import type { ChartPrefs } from '../../hooks/useChartPrefs';
import { formatMetric } from '../../utils';
import { Button } from '../ui/button';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../ui/select';
import { exportCsv } from './csv';
import { curvePoints, type Point } from './curves';

const colors = ['#3b82f6', '#ea580c', '#059669', '#a855f7', '#db2777', '#0891b2'];

interface Props {
  prefs: ChartPrefs;
  summary: BatchMetricsSummary;
  onSelectJob: (id: string) => void;
}

export function ComparisonCurves({ summary, prefs, onSelectJob }: Props) {
  const { t } = useI18n();
  const [metric, setMetric] = useState(summary.latest_columns[0]);
  const candidates = useMemo(
    () => summary.rows.filter((row) => Number.isFinite(row.latest_metrics?.[metric])),
    [summary, metric],
  );
  const [selection, setSelection] = useState<string[] | null>(null);
  const jobs = useMemo(
    () =>
      selection
        ? candidates.filter((j) => selection.includes(j.job_id))
        : candidates.slice(0, colors.length),
    [selection, candidates],
  );

  const [entries, setEntries] = useState(new Map<string, JobMetric[]>());
  const [loading, setLoading] = useState(true);
  const [failed, setFailed] = useState<string[]>([]);
  const [index, setIndex] = useState(0);
  const [revision, setRevision] = useState(0);
  const cache = useRef(new Map<string, Promise<JobMetric[]>>());

  useEffect(() => {
    let active = true;
    setIndex(0);
    setFailed([]);
    setLoading(true);
    const requests = jobs.map(({ job_id }) => {
      const pending = cache.current.get(job_id) ?? api.getJobMetrics(job_id, 0);
      cache.current.set(job_id, pending);
      return pending;
    });
    // Bound memory on large batches even when changing the selection repeatedly.
    for (const id of cache.current.keys()) {
      if (!jobs.some((job) => job.job_id === id)) cache.current.delete(id);
    }
    Promise.allSettled(requests).then((responses) => {
      if (!active) return;
      const data = new Map<string, JobMetric[]>(),
        errors: string[] = [];
      responses.forEach((r, i) => {
        if (r.status === 'fulfilled') data.set(jobs[i].job_id, r.value);
        else errors.push(jobs[i].job_name);
      });
      setEntries(data);
      setFailed(errors);
      setLoading(false);
    });
    return () => {
      active = false;
    };
  }, [jobs, revision]);

  const points = useMemo(
    () =>
      jobs.flatMap((j) => curvePoints(j.job_id, j.job_name, entries.get(j.job_id) ?? [], metric)),
    [jobs, entries, metric],
  );
  const outliers = useMemo(() => points.filter((p) => p.outlier), [points]);
  const chosen = outliers[index];
  const byStep = points.every((p) => Number.isFinite(p.step));
  const axis = byStep ? prefs.stepLabel : t.analytics.sample;
  const selectedIds = jobs.map((j) => j.job_id);

  function save() {
    exportCsv(summary.batch_id + '-curves', [
      ['job_id', 'job_name', 'metric', 'phase', 'step', 'sample', 'value', 'timestamp', 'outlier'],
      ...points.map((p) => [
        p.jobId,
        p.name,
        metric,
        p.phase,
        p.step,
        p.sample,
        p.value,
        p.timestamp,
        Number(p.outlier),
      ]),
    ]);
  }

  return (
    <div className="space-y-3 text-xs">
      <div className="flex flex-wrap items-center gap-2">
        <Select
          value={String(summary.latest_columns.indexOf(metric))}
          onValueChange={(index) => {
            setMetric(summary.latest_columns[Number(index)]);
            setSelection(null);
          }}
        >
          <SelectTrigger aria-label={t.analytics.metric} className="w-full sm:w-64">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {summary.latest_columns.map((key, i) => (
              <SelectItem key={key} value={String(i)}>
                {key}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Button
          variant="outline"
          size="sm"
          className="ml-auto"
          disabled={loading || !jobs.length}
          onClick={() => {
            cache.current.clear();
            setRevision((v) => v + 1);
          }}
        >
          <RefreshCw className="h-3.5 w-3.5" />
          {t.app.refresh}
        </Button>
        <Button variant="outline" size="sm" onClick={save} disabled={loading || !points.length}>
          <Download className="h-3.5 w-3.5" />
          {t.analytics.csv}
        </Button>
      </div>
      <p className="text-[11px] text-[var(--text-muted)]">{t.analytics.pick}</p>
      <div className="flex max-h-28 flex-wrap gap-1.5 overflow-y-auto">
        {candidates.map(({ job_id, job_name }) => {
          const i = selectedIds.indexOf(job_id);
          return (
            <Button
              key={job_id}
              variant="outline"
              size="sm"
              aria-pressed={i >= 0}
              className="max-w-full aria-pressed:bg-[var(--bg-subtle)]"
              title={job_name}
              disabled={i < 0 && jobs.length >= colors.length}
              onClick={() =>
                setSelection(
                  i >= 0 ? selectedIds.filter((id) => id !== job_id) : [...selectedIds, job_id],
                )
              }
            >
              <span
                className="h-2 w-2 shrink-0 rounded-full"
                style={{ background: i >= 0 ? colors[i] : 'var(--border-strong)' }}
              />
              <span className="truncate">{job_name}</span>
            </Button>
          );
        })}
      </div>
      {failed.length > 0 && (
        <p role="alert" className="break-all text-[var(--warning-text)]">
          {t.analytics.failed} {failed.join(', ')}
        </p>
      )}
      {loading ? (
        <p role="status">{t.batches.compareLoading}</p>
      ) : !jobs.length ? null : !points.length ? (
        <p>{t.batches.compareEmpty}</p>
      ) : (
        <>
          <CurvePlot points={points} jobs={jobs} chosen={chosen} byStep={byStep} axis={axis} decimals={prefs.metricDecimals} />
          {points.some((p) => p.phase === 'val') && (
            <p className="text-[11px] text-[var(--text-muted)]">{t.analytics.dashed}</p>
          )}
          <div className="flex flex-wrap items-center gap-1.5">
            <span className="font-medium">
              {t.analytics.outliers} {outliers.length ? `${index + 1} / ${outliers.length}` : '0'}
            </span>
            {chosen && (
              <>
                <Button
                  size="icon-sm"
                  variant="outline"
                  disabled={!index}
                  aria-label={t.analytics.prev}
                  onClick={() => setIndex(index - 1)}
                >
                  <ChevronLeft className="h-4 w-4" />
                </Button>
                <Button
                  size="icon-sm"
                  variant="outline"
                  disabled={index + 1 >= outliers.length}
                  aria-label={t.analytics.next}
                  onClick={() => setIndex(index + 1)}
                >
                  <ChevronRight className="h-4 w-4" />
                </Button>
                <button
                  type="button"
                  className="max-w-full cursor-pointer truncate underline"
                  onClick={() => onSelectJob(chosen.jobId)}
                >
                  {chosen.name}
                </button>
                <span className="font-mono">
                  {chosen.phase} · {axis} {byStep ? chosen.step : chosen.sample} ·{' '}
                  {formatMetric(chosen.value, prefs.metricDecimals)}
                </span>
              </>
            )}
          </div>
          <p className="text-[11px] text-[var(--text-muted)]">{t.analytics.fences}</p>
        </>
      )}
    </div>
  );
}

function CurvePlot({
  points,
  jobs,
  chosen,
  byStep,
  axis,
  decimals,
}: {
  decimals: number;
  points: Point[];
  jobs: BatchMetricsSummary['rows'];
  chosen?: Point;
  byStep: boolean;
  axis: string;
}) {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const element = ref.current;
    if (!element) return;
    const observer = new ResizeObserver(([entry]) => {
      const width = Math.floor(entry.contentRect.width);
      if (!width) return;
      const x = byStep ? 'step' : 'sample';
      // Keep singleton series visible without creating a DOM circle for every
      // measurement in a long training run. Lines and tooltips retain all points.
      const markers = points.length < 150 ? points : points.filter((p) => p.sample === 1);
      const chart = Plot.plot({
        width,
        height: 250,
        marginLeft: 62,
        marginRight: 16,
        marginBottom: 42,
        style: {
          background: 'transparent',
          color: 'var(--text-secondary)',
          fontFamily: 'var(--font-sans)',
        },
        x: { label: axis, ticks: Math.max(2, Math.floor(width / 90)) },
        y: { grid: true, label: null, ticks: 5, tickFormat: (n) => formatMetric(n, decimals) },
        color: { domain: jobs.map((j) => j.job_id), range: colors },
        marks: [
          ...['train', 'val'].map((phase) =>
            Plot.lineY(
              points.filter((p) => p.phase === phase),
              {
                x,
                y: 'value',
                stroke: 'jobId',
                z: 'jobId',
                strokeWidth: 1.8,
                strokeDasharray: phase === 'val' ? '5,3' : undefined,
              },
            ),
          ),
          Plot.dot(markers, { x, y: 'value', fill: 'jobId', r: 2.6 }),
          Plot.dot(
            points.filter((p) => p.outlier),
            { x, y: 'value', r: 4.5, stroke: 'var(--danger-text)' },
          ),
          ...(chosen
            ? [
                Plot.ruleX([chosen], { x, stroke: 'var(--danger-text)', strokeDasharray: '3,3' }),
                Plot.dot([chosen], {
                  x,
                  y: 'value',
                  r: 7,
                  stroke: 'var(--danger-text)',
                  strokeWidth: 2,
                }),
              ]
            : []),
          Plot.tip(
            points,
            Plot.pointer({
              x,
              y: 'value',
              fill: 'var(--bg-surface)',
              stroke: 'var(--border-strong)',
              title: (p: Point) =>
                `${p.name}\n${p.phase} · ${axis} ${p[x]}\n${formatMetric(p.value, decimals)}`,
            }),
          ),
        ],
      });
      element.replaceChildren(chart);
    });
    observer.observe(element);
    return () => observer.disconnect();
  }, [points, jobs, chosen, byStep, axis, decimals]);
  return <div className="tarmac-plot w-full" ref={ref} />;
}
