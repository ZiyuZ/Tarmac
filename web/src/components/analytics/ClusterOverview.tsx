import { InfoTip } from '../ui/InfoTip';
import { lazy, Suspense, useState, type ReactNode } from 'react';
import { Activity, ChevronDown, ChevronRight } from 'lucide-react';
import { useI18n } from '../../i18n';
import type { Node } from '../../types';
import { Card } from '../ui/card';
import { LoadingState } from '../ui/loading-state';
import { summarizeCluster } from './cluster';

const NodeUsagePlot = lazy(() =>
  import('../NodeUsagePlot').then((m) => ({ default: m.NodeUsagePlot })),
);

export function ClusterOverview({ nodes, action }: { nodes: Node[]; action?: ReactNode }) {
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const stats = summarizeCluster(nodes);
  const statsList = [
    [t.analytics.available, `${stats.available} / ${stats.total}`],
    [t.analytics.assigned, stats.assigned],
    [t.analytics.external, stats.external],
    [t.nodes.gpuUtil, stats.utilization === null ? '—' : `${stats.utilization.toFixed(1)}%`],
    [
      t.nodes.vram,
      stats.capacity
        ? `${(stats.used / 1024).toFixed(1)} / ${(stats.capacity / 1024).toFixed(1)} GiB`
        : '—',
    ],
  ] as const;

  return (
    <Card className="@container mb-4 space-y-3 p-3.5">
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
        <h2 className="font-semibold">{t.analytics.overview}</h2>
        <div className="flex items-center gap-3">
          <button
            type="button"
            aria-expanded={open}
            onClick={() => setOpen(!open)}
            className="inline-flex cursor-pointer items-center gap-1 text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
          >
            <Activity className="h-3.5 w-3.5" />
            {t.analytics.trend}
            {open ? (
              <ChevronDown className="h-3.5 w-3.5" />
            ) : (
              <ChevronRight className="h-3.5 w-3.5" />
            )}
          </button>
          {open && <InfoTip label={t.analytics.trend} text={t.analytics.trendHint} />}
          {action}
        </div>
      </div>
      <dl className="grid grid-cols-2 gap-3 @min-[680px]:grid-cols-[1.4fr_1fr_1fr_1fr_1.6fr]">
        {statsList.map(([title, value], index) => (
          <div key={title} className={index === statsList.length - 1 ? 'col-span-2 @min-[680px]:col-span-1' : ''}>
            <dt className="flex min-h-6 items-center gap-1 text-[11px] text-[var(--text-muted)]">
              {title}
              {index === 0 && <InfoTip label={title} text={t.analytics.availableHint} />}
            </dt>
            <dd className="mt-1 text-sm font-semibold tabular-nums">{value}</dd>
          </div>
        ))}
      </dl>
      {open && (
        <Suspense
          fallback={<LoadingState variant="chart" label={t.nodes.usageLoading} className="h-64" />}
        >
          <NodeUsagePlot clusterIds={nodes.map((n) => n.id)} />
        </Suspense>
      )}
    </Card>
  );
}
