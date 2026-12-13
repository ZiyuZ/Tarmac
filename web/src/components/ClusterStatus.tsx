import { Server } from 'lucide-react';
import { usePreviewPopover } from '../hooks/usePreviewPopover';
import { interpolate, useI18n } from '../i18n';
import type { Node } from '../types';
import { Badge } from './ui/badge';
import { Button } from './ui/button';
import { Popover, PopoverContent, PopoverTrigger } from './ui/popover';

interface ClusterStatusProps {
  connected: boolean;
  version: string;
  nodes?: Node[];
  running: number;
  total: number;
  onShowNodes: () => void;
}

export function ClusterStatus({
  connected,
  version,
  nodes,
  running,
  total,
  onShowNodes,
}: ClusterStatusProps) {
  const { t } = useI18n();
  const panel = usePreviewPopover();
  const showNodes = () => {
    panel.close();
    onShowNodes();
  };
  const connection = connected ? t.settings.connected : t.settings.disconnected;
  // Node data stops updating when the event stream drops.
  const liveNodes = connected ? nodes : undefined;
  const online = liveNodes?.filter((node) => node.status === 'online').length ?? 0;
  const summary = liveNodes
    ? interpolate(t.app.nodesOnline, { online, total: liveNodes.length })
    : t.app.nodesUnavailable;

  return (
    <Popover {...panel.root}>
      <PopoverTrigger asChild>
        <Button
          variant="ghost"
          {...panel.trigger}
          aria-label={`${t.settings.controllerTitle} ${connection}, ${summary}`}
          className="gap-1.5 px-1.5 text-[11px] sm:gap-2 sm:px-2"
        >
          <span
            aria-hidden="true"
            className={`size-2 rounded-full ${connected ? 'bg-emerald-500' : 'bg-amber-500 motion-safe:animate-pulse'}`}
          />
          <span className="hidden sm:inline">
            {connected ? t.settings.controllerTitle : connection}
          </span>
          <span aria-hidden="true" className="h-3 w-px bg-[var(--border-hairline)]" />
          <Server className="size-3.5 sm:hidden" />
          <span className="tabular-nums sm:hidden">
            {liveNodes ? `${online}/${liveNodes.length}` : '—'}
          </span>
          <span className="hidden tabular-nums sm:inline">{summary}</span>
        </Button>
      </PopoverTrigger>
      <PopoverContent
        {...panel.panel}
        aria-label={t.settings.controllerTitle + ' · ' + t.app.clusterOverview}
        className="w-96 p-0 sm:w-80"
      >
        <section className="space-y-2 px-3.5 py-3 text-[11px]">
          <div className="flex items-center justify-between gap-2">
            <h2 className="text-xs font-semibold">{t.settings.controllerTitle}</h2>
            <Badge variant={connected ? 'success' : 'warning'}>{connection}</Badge>
          </div>
          <div className="flex items-start justify-between gap-3">
            <span className="shrink-0 text-[var(--text-muted)]">
              {t.settings.controllerVersion}
            </span>
            <code className="min-w-0 text-right [overflow-wrap:anywhere]">{version || '—'}</code>
          </div>
          <div className="flex items-start justify-between gap-3">
            <span className="shrink-0 text-[var(--text-muted)]">{t.settings.endpoint}</span>
            <code className="min-w-0 text-right [overflow-wrap:anywhere]">
              {window.location.origin}
            </code>
          </div>
          {connected && (
            <div className="flex items-center justify-between gap-2">
              <span className="text-[var(--text-muted)]">{t.settings.clusterSummary}</span>
              <span className="tabular-nums">
                {interpolate(t.settings.jobsCount, { running, total })}
              </span>
            </div>
          )}
        </section>
        <div className="flex items-center justify-between border-y border-[var(--border-hairline)] px-3.5 py-2">
          <h2 className="text-xs font-semibold">{t.app.clusterOverview}</h2>
          <Button type="button" variant="ghost" size="xs" onClick={showNodes}>
            {t.app.viewAllNodes}
          </Button>
        </div>
        <div className="max-h-72 divide-y divide-[var(--border-hairline)] overflow-y-auto">
          {!liveNodes || liveNodes.length === 0 ? (
            <div className="px-3.5 py-4 text-center text-xs text-[var(--text-muted)]">
              {liveNodes ? t.app.noNodesConfigured : t.app.nodesUnavailable}
            </div>
          ) : (
            liveNodes.map((node) => {
              const gpuCount = node.gpu_snapshot?.length ?? 0;
              const vramUsed = (node.gpu_snapshot ?? []).reduce((s, g) => s + g.memory_used_mb, 0);
              const vramTotal = (node.gpu_snapshot ?? []).reduce(
                (s, g) => s + g.memory_total_mb,
                0,
              );
              const avgUtil =
                gpuCount > 0
                  ? Math.round(
                      (node.gpu_snapshot ?? []).reduce((s, g) => s + g.utilization, 0) / gpuCount,
                    )
                  : 0;

              return (
                <button
                  key={node.id}
                  type="button"
                  onClick={showNodes}
                  className="w-full px-3.5 py-2.5 text-left transition-colors hover:bg-[var(--bg-hover)]/60 cursor-pointer"
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="flex min-w-0 items-center gap-1.5 font-mono text-xs font-medium text-[var(--text-primary)] [overflow-wrap:anywhere]">
                      <span
                        className={`size-1.5 shrink-0 rounded-full ${
                          node.status === 'online'
                            ? 'bg-emerald-500'
                            : node.status === 'error'
                              ? 'bg-rose-500'
                              : 'bg-zinc-400'
                        }`}
                      />
                      <Server className="size-3 shrink-0 text-[var(--text-muted)]" />
                      {node.id}
                    </span>
                    <span className="shrink-0 tabular-nums font-mono text-[10px] text-[var(--text-muted)]">
                      {t.status[node.status] ?? node.status}
                    </span>
                  </div>
                  <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-0.5 tabular-nums font-mono text-[10px] text-[var(--text-secondary)]">
                    {node.cpu_percent !== undefined && (
                      <span>
                        {t.nodes.cpu} {node.cpu_percent.toFixed(0)}%
                      </span>
                    )}
                    {node.mem_total_mb ? (
                      <span>
                        {t.nodes.ram}{' '}
                        {(node.mem_used_mb ?? 0) > 0
                          ? ((node.mem_used_mb ?? 0) / 1024).toFixed(1)
                          : '0.0'}
                        /{(node.mem_total_mb / 1024).toFixed(1)}G
                      </span>
                    ) : null}
                    {gpuCount > 0 && (
                      <span>
                        GPU {(vramUsed / 1024).toFixed(1)}/{(vramTotal / 1024).toFixed(1)}G ·{' '}
                        {avgUtil}%
                      </span>
                    )}
                  </div>
                </button>
              );
            })
          )}
        </div>
      </PopoverContent>
    </Popover>
  );
}
