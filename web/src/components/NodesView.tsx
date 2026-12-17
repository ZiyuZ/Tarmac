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
import { formatRelativeTime } from '../utils';
import { ClusterOverview } from './analytics/ClusterOverview';
import { NodeGPU } from './NodeGPU';
import { NodeModal } from './NodeModal';
import { NodeStatusBadge } from './StatusBadge';
import { Badge } from './ui/badge';
import { Button } from './ui/button';
import { LoadingState } from './ui/loading-state';
import { ConfirmPopover } from './ui/ConfirmPopover';
import { ConfirmQuestion } from './ui/ConfirmQuestion';
import { Card } from './ui/card';
import { Tooltip, TooltipContent, TooltipTrigger } from './ui/tooltip';
import { useFeedback } from './ui/feedback';
import { Alert } from './ui/alert';

const NodeUsagePlot = lazy(() => import('./NodeUsagePlot').then((m) => ({ default: m.NodeUsagePlot })));

function ResourceMeter({ label, value, percent }: { label: string; value: string; percent?: number }) {
  return (
    <div className="contents flex-auto flex-wrap items-center gap-x-2 gap-y-1 @min-[540px]:flex @min-[540px]:content-end">
      <span className="font-medium text-[var(--text-muted)]">{label}</span>
      {percent !== undefined && (
        <div className="h-1.5 min-w-6 flex-1 overflow-hidden rounded-full bg-[var(--border-hairline)] @min-[540px]:order-last @min-[540px]:basis-full">
          <div
            className="h-full rounded-full bg-[var(--meter)] transition-[width]"
            style={{ width: `${Math.min(100, Math.max(0, percent))}%` }}
          />
        </div>
      )}
      <span className="col-start-3 ml-auto text-right font-mono tabular-nums">{value}</span>
    </div>
  );
}

function NodeResources({ node }: { node: Node }) {
  const { t } = useI18n();
  const {
    cpu_percent: cpu,
    mem_used_mb: used = 0,
    mem_total_mb: memory = 0,
    disk_free_gb: free,
    disk_total_gb: disk = 0,
  } = node;
  if (cpu === undefined && !memory && free === undefined) return null;
  return (
    <div className="grid grid-cols-[auto_minmax(1.5rem,1fr)_auto] items-center gap-2 rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-canvas)] px-3 py-2 text-[11px] @min-[540px]:flex @min-[540px]:items-stretch @min-[540px]:gap-4">
      {cpu !== undefined && <ResourceMeter label={t.nodes.cpu} value={`${cpu.toFixed(1)}%`} percent={cpu} />}
      {memory > 0 && (
        <ResourceMeter
          label={t.nodes.ram}
          value={`${(used / 1024).toFixed(1)} / ${(memory / 1024).toFixed(1)} GB`}
          percent={(used / memory) * 100}
        />
      )}
      {free !== undefined && (
        <ResourceMeter
          label={t.nodes.disk}
          value={disk > 0
            ? `${Math.max(0, disk - free).toFixed(1)} / ${disk.toFixed(1)} GB`
            : interpolate(t.nodes.diskFree, { free: free.toFixed(1) })}
          percent={disk > 0 ? ((disk - free) / disk) * 100 : undefined}
        />
      )}
    </div>
  );
}

interface NodesViewProps {
  nodes: Node[];
  onRefresh: () => void;
  onOpenJob?: (jobId: string) => void;
}

export function NodesView({ nodes, onRefresh, onOpenJob }: NodesViewProps) {
  const { t, lang } = useI18n();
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
      <div className="flex shrink-0 justify-end">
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

      <div className="min-h-0 flex-1 overflow-y-auto">
        {nodes.length > 0 && <ClusterOverview nodes={nodes} />}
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
                <Card key={node.id} className="@container flex min-w-0 flex-col justify-between p-3.5">
                  <div>
                    <div className="flex flex-wrap items-start justify-between gap-2">
                      <div className="min-w-0 flex-auto basis-60 space-y-1 [overflow-wrap:anywhere]">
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
                        <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[11px] text-[var(--text-muted)]">
                          <span className="font-mono">{node.kind}</span>
                          {node.kind === 'ssh' && node.ssh_host && (
                            <span className="font-mono">
                              {node.ssh_user ? `${node.ssh_user}@` : ''}
                              {node.ssh_host}:{node.ssh_port || 22}
                            </span>
                          )}
                          {node.kind === 'direct' && node.worker_url && (
                            <span className="font-mono">{node.worker_url}</span>
                          )}
                          {node.os_info && <span>{node.os_info}</span>}
                          {node.priority !== 0 && (
                            <span className="font-mono">
                              {t.nodes.priority} {node.priority}
                            </span>
                          )}
                          {node.last_seen_at ? (
                            <span>
                              {t.nodes.seen}{' '}
                              <span className="tabular-nums font-mono">
                                {formatRelativeTime(node.last_seen_at, lang)}
                              </span>
                            </span>
                          ) : null}
                        </div>
                      </div>

                      <div className="flex flex-wrap items-center gap-1">
                        {!isOnline && node.status !== 'starting' && (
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
                        )}
                        {(isOnline || node.auto_connect) && (
                          <ConfirmPopover
                            question={t.nodes.stopQuestion}
                            name={node.id}
                            dismissLabel={t.common.cancel}
                            confirmLabel={t.common.confirmStop}
                            onConfirm={() => runAction(node.id, () => api.stopNode(node.id))}
                          >
                            <Button size="sm" variant="outline" disabled={busy}>
                              <PowerOff className="h-3 w-3" />
                              {t.nodes.stop}
                            </Button>
                          </ConfirmPopover>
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

                        {!node.is_default && (
                          <Tooltip>
                            <TooltipTrigger asChild>
                              <Button
                                size="icon-sm"
                                aria-label={t.nodes.setDefaultTooltip}
                                variant="ghost"
                                disabled={busy}
                                onClick={() => runAction(node.id, () => api.setDefaultNode(node.id))}
                              >
                                <Star className="h-3.5 w-3.5" />
                              </Button>
                            </TooltipTrigger>
                            <TooltipContent>{t.nodes.setDefaultTooltip}</TooltipContent>
                          </Tooltip>
                        )}

                        <Tooltip>
                          <TooltipTrigger asChild>
                            <Button
                              size="icon-sm"
                              aria-label={t.nodes.editTooltip}
                              variant="ghost"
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
                              variant="ghost"
                              disabled={busy}
                              aria-label={t.common.delete}
                              onClick={async () => {
                                const ok = await feedback.confirm({
                                  title: <ConfirmQuestion template={t.nodes.confirmDelete} name={node.id} />,
                                  description: t.nodes.deleteReferences,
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
                      <div className="mt-2.5 rounded-lg [overflow-wrap:anywhere] border border-[var(--danger-border)] bg-[var(--danger-soft)] px-2.5 py-1.5 font-mono text-[11px] text-[var(--danger-text)]">
                        {node.last_error}
                      </div>
                    )}

                    {node.tags && node.tags.length > 0 && (
                      <div className="mt-2.5 flex flex-wrap gap-1.5">
                        {node.tags.map((tag) => (
                          <Badge key={tag} className="rounded-md font-mono text-[10px] whitespace-normal [overflow-wrap:anywhere]">
                            {tag}
                          </Badge>
                        ))}
                      </div>
                    )}

                    <div className="mt-4 space-y-2.5">
                      <NodeResources node={node} />

                      {node.gpu_probe_error && (
                        <Alert tone="warning" className="break-words">
                          {node.gpu_probe_error === 'pending' ? t.waiting.gpu_probe : t.nodes.probeFailed}
                          {node.gpu_sampled_at && ` · ${formatRelativeTime(node.gpu_sampled_at, lang)}`}
                          {node.gpu_probe_error !== 'pending' && (
                            <div className="mt-1 text-[11px] [overflow-wrap:anywhere]">{node.gpu_probe_error}</div>
                          )}
                        </Alert>
                      )}
                      {node.gpu_probe_error && !node.gpu_snapshot?.length ? null : !node.gpu_snapshot || node.gpu_snapshot.length === 0 ? (
                        <div className="rounded-lg border border-dashed border-[var(--border-hairline)] px-3 py-3 text-center text-[11px] text-[var(--text-muted)]">
                          {isOnline ? t.nodes.noGpus : t.nodes.startToViewGpus}
                        </div>
                      ) : (
                        node.gpu_snapshot.map((gpu) => (
                          <NodeGPU key={gpu.uuid || gpu.index} gpu={gpu} onOpenJob={onOpenJob} />
                        ))
                      )}

                      {/* Expandable Usage History Chart */}
                      <div className="border-t border-[var(--border-hairline)] pt-2.5">
                        <button
                          type="button"
                          aria-expanded={!!expandedUsage[node.id]}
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
                          <Suspense
                            fallback={<LoadingState variant="chart" label={t.nodes.usageLoading} className="mt-2 h-64" />}
                          >
                            <NodeUsagePlot nodeId={node.id} />
                          </Suspense>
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
