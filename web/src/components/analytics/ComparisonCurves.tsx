import { useEffect, useMemo, useRef, useState } from 'react';
import { SeriesLegend, SeriesPicker } from '../SeriesLegend';
import { MetricChart, palette, type MetricSeries } from '../MetricChart';
import { RefreshCw } from 'lucide-react';
import { api } from '../../api';
import { useI18n } from '../../i18n';
import type { BatchMetricsSummary, JobMetric } from '../../types';
import { Button } from '../ui/button';
import { LoadingState } from '../ui/loading-state';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../ui/select';
import { createPortal } from 'react-dom';
import { ExportCsvButton } from './ExportCsvButton';
import { exportCsv } from './csv';
import { curvePoints } from './curves';
import { coordinateAxis, coordinateDetail, curveAxis } from './metrics';
import type { ComparisonColumn } from './comparison';

const colors = palette.slice(0, 6);

interface Props {
  exportSlot: HTMLDivElement | null;
  summary: BatchMetricsSummary;
  columns: ComparisonColumn[];
}

export function ComparisonCurves({ exportSlot, summary, columns }: Props) {
  const { t } = useI18n();
  const [metricId, setMetricId] = useState('');
  const metric = columns.find((column) => column.id === metricId) ?? columns[0];
  const candidates = useMemo(
    () => summary.rows.filter((row) => Number.isFinite(metric.sample(row)?.value)),
    [summary, metric],
  );
  const [highlight, setHighlight] = useState<string | null>(null);
  const [selection, setSelection] = useState<string[] | null>(null);
  const jobs = useMemo(
    () =>
      selection && metric.id === metricId
        ? candidates.filter((j) => selection.includes(j.job_name))
        : candidates.slice(0, colors.length),
    [selection, candidates, metric.id, metricId],
  );

  const [entries, setEntries] = useState(new Map<string, JobMetric[]>());
  const [loading, setLoading] = useState(true);
  const [failed, setFailed] = useState<string[]>([]);
  const [revision, setRevision] = useState(0);
  const cache = useRef(new Map<string, Promise<JobMetric[]>>());

  useEffect(() => {
    let active = true;
    setPin(null);
    setFailed([]);
    setLoading(true);
    const requests = jobs.map(({ job_id }) => {
      const pending = cache.current.get(job_id) ?? api.getJobMetrics(job_id, 0);
      cache.current.set(job_id, pending);
      return pending;
    });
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
  const x = useMemo(() => curveAxis(points), [points]);
  const { axis, formatX } = coordinateAxis(x, t.analytics.sample);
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
            })),
        }))
        .filter((s) => s.points.length),
    [jobs, points, x],
  );

  function save() {
    exportCsv(summary.batch_id + '-curves', [
      ['job_id', 'job_name', 'metric', 'phase', 'epoch', 'step', 'sample', 'value', 'timestamp'],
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
      ]),
    ]);
  }

  return (
    <div className="min-h-0 space-y-3 overflow-y-auto text-xs">
      <div className="flex flex-wrap items-center gap-2">
        <Select
          value={metric.id}
          onValueChange={(id) => {
            setMetricId(id);
            setSelection(null);
            setHighlight(null);
          }}
        >
          <SelectTrigger aria-label={t.analytics.metric} className="w-full sm:w-64">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {columns.map((column) => (
              <SelectItem key={column.id} value={column.id}>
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
          <span className="max-sm:sr-only">{t.app.refresh}</span>
        </Button>
        {exportSlot &&
          createPortal(
            <ExportCsvButton onClick={save} disabled={loading || !points.length} />,
            exportSlot,
          )}
        <SeriesPicker
          names={candidates.map((j) => j.job_name)}
          selected={jobs.map((j) => j.job_name)}
          limit={colors.length}
          onChange={(names) => {
            setMetricId(metric.id);
            setSelection(names);
          }}
        />
      </div>
      <SeriesLegend items={series} onFocusChange={setHighlight} />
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
        <MetricChart
          highlight={highlight}
          series={series}
          axis={axis}
          formatX={formatX}
          smooth={false}
          pinned={pin}
          onPin={(position) => setPin((current) => (current === position ? null : position))}
        />
      )}
    </div>
  );
}
