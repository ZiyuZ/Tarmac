import { lazy, Suspense, useState } from 'react';
import {
  Activity,
  ChevronDown,
  ChevronRight,
  Edit3,
  Pause,
  Play,
  Plus,
  PowerOff,
  Server,
  Star,
  Trash2,
} from 'lucide-react';
import { api } from '../api';
import { interpolate, useI18n } from '../i18n';
import type { Node } from '../types';
import type { Theme } from '../hooks/useTheme';
import { formatRelativeTime } from '../utils';
import { NodeModal } from './NodeModal';
import { NodeStatusBadge } from './StatusBadge';
import { Badge } from './ui/badge';
import { Button } from './ui/button';
import { Card } from './ui/card';
import { Tooltip, TooltipContent, TooltipTrigger } from './ui/tooltip';
import { useFeedback } from './ui/feedback';
import { Alert } from './ui/alert';

const NodeUsagePlot = lazy(() => import('./NodeUsagePlot').then((m) => ({ default: m.NodeUsagePlot })));

interface NodesViewProps {
  nodes: Node[];
  theme: Theme;
  onRefresh: () => void;
}

export function NodesView({ nodes, theme, onRefresh }: NodesViewProps) {
  const { t } = useI18n();
  const feedback = useFeedback();
  const [modalOpen, setModalOpen] = useState(false);
  const [editingNode, setEditingNode] = useState<Node | null>(null);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [actionError, setActionError] = useState('');
  const [expandedUsage, setExpandedUsage] = useState<Record<string, boolean>>({});

  const runAction = async (id: string, fn: () => Promise<unknown>) => {
    setBusyId(id);
    setActionError('');
    try {
      await fn();
      onRefresh();
    } catch (err) {
      setActionError(err instanceof Error ? err.message : 'Node action failed');
    } finally {
      setBusyId(null);
    }
  };

  return (
    <div className="flex h-full min-h-0 flex-col gap-3">
      <div className="flex shrink-0 items-center justify-end">
        <Button
          className="h-8"
          onClick={() => {
            setEditingNode(null);
            setModalOpen(true);
          }}
        >
          <Plus className="h-3.5 w-3.5" />
          {t.nodes.addNode}
        </Button>
      </div>

      {actionError && (
        <Alert tone="danger" className="shrink-0">
          {actionError}
        </Alert>
      )}

      <div className="min-h-0 flex-1 overflow-y-auto pr-1">
        {nodes.length === 0 ? (
          <Card className="border-dashed px-6 py-12 text-center">
            <p className="text-sm font-medium text-[var(--text-secondary)]">{t.nodes.emptyTitle}</p>
            <p className="mt-1 text-xs text-[var(--text-muted)]">{t.nodes.emptyDesc}</p>
          </Card>
        ) : (
          <div className="grid grid-cols-1 gap-4 pb-2 lg:grid-cols-2">
            {nodes.map((node) => {
              const isOnline = node.status === 'online';
              const busy = busyId === node.id;

              return (
                <Card key={node.id} className="flex flex-col justify-between p-4">
                  <div>
                    <div className="flex flex-wrap items-start justify-between gap-2">
                      <div className="space-y-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <Server className="h-4 w-4 text-[var(--text-muted)]" />
                          <span className="font-mono text-sm font-semibold text-[var(--text-primary)]">
                            {node.id}
                          </span>
                          <NodeStatusBadge status={node.status} paused={node.paused} />
                          {node.is_default && (
                            <Badge variant="warning">
                              <Star className="h-2.5 w-2.5 fill-current" />
                              {t.nodes.defaultBadge}
                            </Badge>
                          )}
                        </div>
                        <div className="flex flex-wrap items-center gap-2 text-[11px] text-[var(--text-muted)]">
                          <span className="font-mono">{node.kind}</span>
                          {node.kind === 'ssh' && node.ssh_host && (
                            <span className="font-mono">
                              · {node.ssh_user ? `${node.ssh_user}@` : ''}
                              {node.ssh_host}:{node.ssh_port || 22}
                            </span>
                          )}
                          {node.kind === 'direct' && node.worker_url && (
                            <span className="font-mono">· {node.worker_url}</span>
                          )}
                          {node.os_info && <span>· {node.os_info}</span>}
                          {node.priority !== 0 && (
                            <span className="font-mono">
                              · {t.nodes.priority} {node.priority}
                            </span>
                          )}
                          {node.last_seen_at ? (
                            <span>
                              · {t.nodes.seen}{' '}
                              <span className="tabular-nums font-mono">
                                {formatRelativeTime(node.last_seen_at)}
                              </span>
                            </span>
                          ) : null}
                        </div>
                      </div>

                      <div className="flex flex-wrap items-center gap-1">
                        {!isOnline ? (
                          <Button
                            size="sm"
                            variant="outline"
                            disabled={busy}
                            onClick={() => runAction(node.id, () => api.startNode(node.id))}
                            className="border-[var(--success-border)] bg-[var(--success-soft)] text-[var(--success-text)] hover:bg-emerald-500/20"
                          >
                            <Play className="h-3 w-3" />
                            {t.nodes.start}
                          </Button>
                        ) : (
                          <Button
                            size="sm"
                            variant="outline"
                            disabled={busy}
                            onClick={() => runAction(node.id, () => api.stopNode(node.id))}
                          >
                            <PowerOff className="h-3 w-3" />
                            {t.nodes.stop}
                          </Button>
                        )}

                        {node.paused ? (
                          <Button
                            size="sm"
                            variant="outline"
                            disabled={busy}
                            onClick={() => runAction(node.id, () => api.resumeNode(node.id))}
                            className="border-[var(--warning-border)] bg-[var(--warning-soft)] text-[var(--warning-text)] hover:bg-amber-500/20"
                          >
                            <Play className="h-3 w-3" />
                            {t.nodes.resume}
                          </Button>
                        ) : (
                          <Button
                            size="sm"
                            variant="outline"
                            disabled={busy}
                            onClick={() => runAction(node.id, () => api.pauseNode(node.id))}
                          >
                            <Pause className="h-3 w-3" />
                            {t.nodes.pause}
                          </Button>
                        )}

                        <Tooltip>
                          <TooltipTrigger asChild>
                            <Button
                              size="icon-sm"
                              aria-label={node.is_default ? t.nodes.isDefaultTooltip : t.nodes.setDefaultTooltip}
                              variant="outline"
                              disabled={busy}
                              onClick={() => {
                                if (!node.is_default) {
                                  runAction(node.id, () => api.setDefaultNode(node.id));
                                }
                              }}
                              className={node.is_default ? 'cursor-default' : undefined}
                            >
                              <Star
                                className={`h-3.5 w-3.5 ${
                                  node.is_default
                                    ? 'fill-current text-amber-500'
                                    : 'text-[var(--text-muted)]'
                                }`}
                              />
                            </Button>
                          </TooltipTrigger>
                          <TooltipContent>
                            {node.is_default
                              ? t.nodes.isDefaultTooltip
                              : t.nodes.setDefaultTooltip}
                          </TooltipContent>
                        </Tooltip>

                        <Tooltip>
                          <TooltipTrigger asChild>
                            <Button
                              size="icon-sm"
                              aria-label={t.nodes.editTooltip}
                              variant="outline"
                              onClick={() => {
                                setEditingNode(node);
                                setModalOpen(true);
                              }}
                            >
                              <Edit3 className="h-3.5 w-3.5" />
                            </Button>
                          </TooltipTrigger>
                          <TooltipContent>{t.nodes.editTooltip}</TooltipContent>
                        </Tooltip>

                        <Tooltip>
                          <TooltipTrigger asChild>
                            <Button
                              size="icon-sm"
                              variant="outline"
                              disabled={busy}
                              aria-label={t.common.delete}
                              onClick={async () => {
                                const ok = await feedback.confirm({
                                  title: interpolate(t.nodes.confirmDelete, { id: node.id }),
                                  confirmLabel: t.common.delete,
                                  destructive: true,
                                });
                                if (ok) runAction(node.id, () => api.deleteNode(node.id));
                              }}
                              className="hover:bg-[var(--danger-soft)] hover:text-[var(--danger-text)]"
                            >
                              <Trash2 className="h-3.5 w-3.5" />
                            </Button>
                          </TooltipTrigger>
                          <TooltipContent>{t.nodes.deleteTooltip}</TooltipContent>
                        </Tooltip>
                      </div>
                    </div>

                    {node.last_error && (
                      <div className="mt-2.5 rounded-lg border border-[var(--danger-border)] bg-[var(--danger-soft)] px-2.5 py-1.5 font-mono text-[11px] text-[var(--danger-text)]">
                        {node.last_error}
                      </div>
                    )}

                    {node.tags && node.tags.length > 0 && (
                      <div className="mt-2.5 flex flex-wrap gap-1.5">
                        {node.tags.map((tag) => (
                          <Badge key={tag} className="rounded-md font-mono text-[10px]">
                            {tag}
                          </Badge>
                        ))}
                      </div>
                    )}

                    <div className="mt-4 space-y-2.5">
                      {/* Live CPU, RAM & Disk Telemetry */}
                      {(node.cpu_percent !== undefined ||
                        (node.mem_total_mb ?? 0) > 0 ||
                        node.disk_free_gb !== undefined) && (
                        <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
                          {node.cpu_percent !== undefined && (
                            <div className="rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-canvas)] px-3 py-2">
                              <div className="flex items-center justify-between text-[11px]">
                                <span className="font-medium text-[var(--text-muted)]">
                                  {t.nodes.cpu}
                                </span>
                                <span className="tabular-nums font-mono text-[var(--text-primary)]">
                                  {node.cpu_percent.toFixed(1)}%
                                </span>
                              </div>
                              <div className="mt-1.5 h-1.5 w-full overflow-hidden rounded-full bg-[var(--bg-subtle)]">
                                <div
                                  className="h-full rounded-full bg-zinc-700 transition-all dark:bg-zinc-300"
                                  style={{
                                    width: `${Math.min(100, Math.max(0, node.cpu_percent))}%`,
                                  }}
                                />
                              </div>
                            </div>
                          )}

                          {(node.mem_total_mb ?? 0) > 0 && (
                            <div className="rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-canvas)] px-3 py-2">
                              <div className="flex items-center justify-between text-[11px]">
                                <span className="font-medium text-[var(--text-muted)]">
                                  {t.nodes.ram}
                                </span>
                                <span className="tabular-nums font-mono text-[var(--text-primary)]">
                                  {((node.mem_used_mb ?? 0) / 1024).toFixed(1)} /{' '}
                                  {((node.mem_total_mb ?? 0) / 1024).toFixed(1)} GB
                                </span>
                              </div>
                              <div className="mt-1.5 h-1.5 w-full overflow-hidden rounded-full bg-[var(--bg-subtle)]">
                                <div
                                  className="h-full rounded-full bg-zinc-700 transition-all dark:bg-zinc-300"
                                  style={{
                                    width: `${Math.min(
                                      100,
                                      ((node.mem_used_mb ?? 0) / (node.mem_total_mb ?? 1)) * 100,
                                    )}%`,
                                  }}
                                />
                              </div>
                            </div>
                          )}

                          {node.disk_free_gb !== undefined && (
                            <div className="rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-canvas)] px-3 py-2">
                              <div className="flex items-center justify-between text-[11px]">
                                <span className="font-medium text-[var(--text-muted)]">
                                  {t.nodes.disk}
                                </span>
                                <span className="tabular-nums font-mono text-[var(--text-primary)]">
                                  {(node.disk_total_gb ?? 0) > 0
                                    ? `${interpolate(t.nodes.diskFree, {
                                        free: node.disk_free_gb.toFixed(0),
                                      })} / ${(node.disk_total_gb ?? 0).toFixed(0)} GB`
                                    : interpolate(t.nodes.diskFree, {
                                        free: node.disk_free_gb.toFixed(1),
                                      })}
                                </span>
                              </div>
                              <div className="mt-1.5 h-1.5 w-full overflow-hidden rounded-full bg-[var(--bg-subtle)]">
                                <div
                                  className="h-full rounded-full bg-zinc-700 transition-all dark:bg-zinc-300"
                                  style={{
                                    width: `${
                                      (node.disk_total_gb ?? 0) > 0
                                        ? Math.min(
                                            100,
                                            Math.max(
                                              0,
                                              (((node.disk_total_gb ?? 0) - node.disk_free_gb) /
                                                (node.disk_total_gb ?? 1)) *
                                                100,
                                            ),
                                          )
                                        : 0
                                    }%`,
                                  }}
                                />
                              </div>
                            </div>
                          )}
                        </div>
                      )}

                      {!node.gpu_snapshot || node.gpu_snapshot.length === 0 ? (
                        <div className="rounded-lg border border-dashed border-[var(--border-hairline)] px-3 py-3 text-center text-[11px] text-[var(--text-muted)]">
                          {isOnline ? t.nodes.noGpus : t.nodes.startToViewGpus}
                        </div>
                      ) : (
                        node.gpu_snapshot.map((gpu) => {
                          const vramPct =
                            gpu.memory_total_mb > 0
                              ? Math.min(100, (gpu.memory_used_mb / gpu.memory_total_mb) * 100)
                              : 0;
                          const usedGB = (gpu.memory_used_mb / 1024).toFixed(1);
                          const totalGB = (gpu.memory_total_mb / 1024).toFixed(1);

                          return (
                            <Tooltip key={gpu.uuid || gpu.index}>
                              <TooltipTrigger asChild>
                                <div className="rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-canvas)] px-3 py-2">
                                  <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                                    <div className="flex flex-wrap items-center gap-2">
                                      <span className="font-mono text-[11px] font-semibold text-[var(--text-muted)]">
                                        GPU {gpu.index}
                                      </span>
                                      <span className="font-medium text-[var(--text-primary)]">
                                        {gpu.name}
                                      </span>
                                      {gpu.assigned_job_id && (
                                        <Badge
                                          variant="info"
                                          className="rounded px-1.5 py-0 font-mono text-[10px]"
                                        >
                                          {gpu.assigned_job_id}
                                        </Badge>
                                      )}
                                    </div>
                                    <div className="flex items-center gap-1.5 tabular-nums text-[11px] text-[var(--text-secondary)]">
                                      {gpu.external_busy && (
                                        <span className="font-medium text-[var(--warning-text)]">{t.nodes.externalBusy}</span>
                                      )}
                                      <span className="font-mono">
                                        {usedGB} / {totalGB} GB · {gpu.utilization}%
                                      </span>
                                      <span>{t.nodes.util}</span>
                                    </div>
                                  </div>
                                  <div className="mt-1.5 h-1.5 w-full overflow-hidden rounded-full bg-[var(--bg-subtle)]">
                                    <div
                                      className={`h-full rounded-full transition-all ${
                                        gpu.external_busy
                                          ? 'bg-zinc-500/70 dark:bg-zinc-600'
                                          : 'bg-amber-500/80 dark:bg-amber-400/80'
                                      }`}
                                      style={{ width: `${vramPct}%` }}
                                    />
                                  </div>
                                </div>
                              </TooltipTrigger>
                              <TooltipContent>
                                {gpu.external_busy
                                  ? t.nodes.externalVramTip
                                  : t.nodes.tarmacVramTip}
                              </TooltipContent>
                            </Tooltip>
                          );
                        })
                      )}

                      {/* Expandable Usage History Chart */}
                      <div className="border-t border-[var(--border-hairline)] pt-2.5">
                        <button
                          type="button"
                          onClick={() =>
                            setExpandedUsage((prev) => ({
                              ...prev,
                              [node.id]: !prev[node.id],
                            }))
                          }
                          className="flex items-center gap-1.5 text-xs font-medium text-[var(--text-secondary)] hover:text-[var(--text-primary)] cursor-pointer"
                        >
                          {expandedUsage[node.id] ? (
                            <ChevronDown className="h-3.5 w-3.5" />
                          ) : (
                            <ChevronRight className="h-3.5 w-3.5" />
                          )}
                          <Activity className="h-3.5 w-3.5 text-[var(--text-muted)]" />
                          {t.nodes.usageHistory}
                        </button>
                        {expandedUsage[node.id] && (
                          <Suspense fallback={<span role="status">{t.app.loading}</span>}><NodeUsagePlot nodeId={node.id} theme={theme} /></Suspense>
                        )}
                      </div>
                    </div>
                  </div>
                </Card>
              );
            })}
          </div>
        )}
      </div>

      <NodeModal
        open={modalOpen}
        editingNode={editingNode}
        onClose={() => setModalOpen(false)}
        onSaved={onRefresh}
      />
    </div>
  );
}
