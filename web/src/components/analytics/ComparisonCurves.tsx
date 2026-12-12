import { useEffect, useMemo, useRef, useState } from 'react';
import { MetricChart, palette, type MetricSeries } from '../MetricChart';
import { ChevronLeft, ChevronRight, Download, RefreshCw } from 'lucide-react';
import { api } from '../../api';
import { useI18n } from '../../i18n';
import type { BatchMetricsSummary, JobMetric } from '../../types';
import type { ChartPrefs } from '../../hooks/useChartPrefs';
import { formatMetric } from '../../utils';
import { Button } from '../ui/button';
import { LoadingState } from '../ui/loading-state';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../ui/select';
import { exportCsv } from './csv';
import { curvePoints } from './curves';
import { coordinateDetail, curveAxis } from './metrics';
import type { ComparisonColumn } from './comparison';

const colors = palette.slice(0, 6);

interface Props {
  prefs: ChartPrefs;
  summary: BatchMetricsSummary;
  columns: ComparisonColumn[];
  onSelectJob: (id: string) => void;
}

export function ComparisonCurves({ summary, columns, prefs, onSelectJob }: Props) {
  const { t } = useI18n();
  const [metricIndex, setMetricIndex] = useState(0);
  const metric = columns[metricIndex] ?? columns[0];
  const candidates = useMemo(
    () => summary.rows.filter((row) => Number.isFinite(metric.sample(row)?.value)),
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
    setPin(null);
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
      jobs.flatMap((j) =>
        curvePoints(j.job_id, j.job_name, entries.get(j.job_id) ?? [], metric.key, metric.phase),
      ),
    [jobs, entries, metric],
  );
  const outliers = useMemo(() => points.filter((p) => p.outlier), [points]);
  const chosen = outliers[index];
  const x = useMemo(() => curveAxis(points), [points]);
  const axis = x === 'epoch' ? 'Epoch' : x === 'step' ? 'Step' : t.analytics.sample;
  const selectedIds = jobs.map((j) => j.job_id);
  const [pin, setPin] = useState<number | null>(null);
  const series = useMemo<MetricSeries[]>(
    () =>
      jobs
        .map((job, i) => ({
          name: job.job_name,
          color: colors[i],
          points: points
            .filter((p) => p.jobId === job.job_id)
            .map((p) => ({
              x: p[x]!,
              raw: p.value,
              value: p.value,
              detail: coordinateDetail(x, p.epoch, p.step),
              outlier: p.outlier,
              focused: p === chosen,
            })),
        }))
        .filter((s) => s.points.length),
    [jobs, points, x, chosen],
  );

  function save() {
    exportCsv(summary.batch_id + '-curves', [
      [
        'job_id',
        'job_name',
        'metric',
        'phase',
        'epoch',
        'step',
        'sample',
        'value',
        'timestamp',
        'outlier',
      ],
      ...points.map((p) => [
        p.jobId,
        p.name,
        metric.key,
        p.phase,
        p.epoch,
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
          value={String(metricIndex)}
          onValueChange={(index) => {
            setMetricIndex(Number(index));
            setSelection(null);
          }}
        >
          <SelectTrigger aria-label={t.analytics.metric} className="w-full sm:w-64">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {columns.map((column, i) => (
              <SelectItem key={column.id} value={String(i)}>
                {column.name}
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
      {loading && !points.length ? (
        <LoadingState variant="chart" label={t.batches.compareLoading} className="h-64" />
      ) : !jobs.length ? null : !points.length ? (
        <p>{t.batches.compareEmpty}</p>
      ) : (
        <>
          <MetricChart
            series={series}
            axis={axis}
            smooth={false}
            pinned={pin ?? chosen?.[x] ?? null}
            onPin={(position) => setPin((current) => (current === position ? null : position))}
          />
          {chosen && (
            <>
              <div className="flex flex-wrap items-center gap-1.5">
                <span className="font-medium">
                  {t.analytics.outliers} {index + 1} / {outliers.length}
                </span>
                <Button
                  size="icon-sm"
                  variant="outline"
                  disabled={!index}
                  aria-label={t.analytics.prev}
                  onClick={() => {
                    setPin(null);
                    setIndex(index - 1);
                  }}
                >
                  <ChevronLeft className="h-4 w-4" />
                </Button>
                <Button
                  size="icon-sm"
                  variant="outline"
                  disabled={index + 1 >= outliers.length}
                  aria-label={t.analytics.next}
                  onClick={() => {
                    setPin(null);
                    setIndex(index + 1);
                  }}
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
                  {chosen.phase} · {axis} {chosen[x]} ·{' '}
                  {formatMetric(chosen.value, prefs.metricDecimals)}
                </span>
              </div>
              <p className="text-[11px] text-[var(--text-muted)]">{t.analytics.fences}</p>
            </>
          )}
        </>
      )}
    </div>
  );
}
