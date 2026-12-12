import { lazy, Suspense, useState } from 'react';
import { Activity, ChevronDown, ChevronRight } from 'lucide-react';
import type { Theme } from '../../hooks/useTheme';
import { useI18n } from '../../i18n';
import type { Node } from '../../types';
import { Card } from '../ui/card';
import { summarizeCluster } from './cluster';

const NodeUsagePlot = lazy(() =>
  import('../NodeUsagePlot').then((m) => ({ default: m.NodeUsagePlot })),
);

export function ClusterOverview({ nodes, theme }: { nodes: Node[]; theme: Theme }) {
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
    <Card className="mb-4 space-y-3 p-4">
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
        <h2 className="font-semibold">
          {t.analytics.overview}
          <span className="ml-2 font-normal text-[var(--text-muted)]">
            {stats.online} / {nodes.length} {t.status.online}
          </span>
        </h2>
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
      </div>
      <dl className="grid grid-cols-2 gap-3 md:grid-cols-6">
        {statsList.map(([title, value], index) => (
          <div key={title} className={index === statsList.length - 1 ? 'col-span-2' : ''}>
            <dt className="text-[11px] text-[var(--text-muted)]">{title}</dt>
            <dd className="mt-1 text-sm font-semibold tabular-nums">{value}</dd>
          </div>
        ))}
      </dl>
      <p className="text-[11px] text-[var(--text-muted)]">{t.analytics.availableHint}</p>
      {open && (
        <Suspense
          fallback={
            <span role="status" className="text-xs">
              {t.nodes.usageLoading}
            </span>
          }
        >
          <NodeUsagePlot clusterIds={nodes.map((n) => n.id)} theme={theme} />
          <p className="text-[11px] text-[var(--text-muted)]">{t.analytics.trendHint}</p>
        </Suspense>
      )}
    </Card>
  );
}
