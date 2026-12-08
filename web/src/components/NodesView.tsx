import { useState } from 'react';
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
import { NodeUsagePlot } from './NodeUsagePlot';
import { NodeStatusBadge } from './StatusBadge';
import { Badge } from './ui/badge';
import { Button } from './ui/button';
import { Card } from './ui/card';
import { Tooltip, TooltipContent, TooltipTrigger } from './ui/tooltip';

interface NodesViewProps {
  nodes: Node[];
  theme: Theme;
  onRefresh: () => void;
}

export function NodesView({ nodes, theme, onRefresh }: NodesViewProps) {
  const { t } = useI18n();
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
        <div className="shrink-0 rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-600 dark:text-rose-300">
          {actionError}
        </div>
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
                          {node.os_info && <span>· {node.os_info}</span>}
                          <span className="font-mono">· P{node.priority}</span>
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
                            className="border-emerald-500/30 bg-emerald-500/10 text-emerald-700 hover:bg-emerald-500/20 dark:text-emerald-300"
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
                            className="border-amber-500/30 bg-amber-500/10 text-amber-700 hover:bg-amber-500/20 dark:text-amber-300"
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
                              variant="outline"
                              disabled={busy || node.is_default}
                              onClick={() =>
                                runAction(node.id, () => api.setDefaultNode(node.id))
                              }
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

                        <Button
                          size="icon-sm"
                          variant="outline"
                          onClick={() => {
                            setEditingNode(node);
                            setModalOpen(true);
                          }}
                          title={t.nodes.editTooltip}
                        >
                          <Edit3 className="h-3.5 w-3.5" />
                        </Button>

                        <Tooltip>
                          <TooltipTrigger asChild>
                            <Button
                              size="icon-sm"
                              variant="outline"
                              disabled={busy || node.is_default}
                              onClick={() =>
                                runAction(node.id, () => api.setDefaultNode(node.id))
                              }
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

                        <Button
                          size="icon-sm"
                          variant="outline"
                          disabled={busy}
                          onClick={() => {
                            if (window.confirm(interpolate(t.nodes.confirmDelete, { id: node.id }))) {
                              runAction(node.id, () => api.deleteNode(node.id));
                            }
                          }}
                          className="hover:bg-rose-500/10 hover:text-rose-500"
                          title={t.nodes.deleteTooltip}
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                        </Button>
                      </div>
                    </div>

                    {node.last_error && (
                      <div className="mt-2.5 rounded-lg border border-rose-500/25 bg-rose-500/10 px-2.5 py-1.5 font-mono text-[11px] text-rose-600 dark:text-rose-300">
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
                                        <span className="h-1.5 w-1.5 rounded-full bg-amber-500" />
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
                                          ? 'bg-amber-500/80 dark:bg-amber-400/80'
                                          : 'bg-zinc-800 dark:bg-zinc-200'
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
                          <NodeUsagePlot nodeId={node.id} theme={theme} />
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
