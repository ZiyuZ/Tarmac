import { EmptyState } from './ui/EmptyState';
import { useRowActions } from '../hooks/useRowActions';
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
import { api, ApiError } from '../api';
import { useI18n } from '../i18n';
import type { Node } from '../types';
import { formatRelativeTime } from '../utils';
import { ClusterOverview } from './analytics/ClusterOverview';
import { NodeResources } from './NodeResources';
import { NodeGPU } from './NodeGPU';
import { NodeModal } from './NodeModal';
import { NodeStatusBadge } from './StatusBadge';
import { Badge } from './ui/badge';
import { Button } from './ui/button';
import { LoadingState } from './ui/loading-state';
import { ConfirmPopover } from './ui/ConfirmPopover';
import { ConfirmQuestion } from './ui/ConfirmQuestion';
import { Card } from './ui/card';
import { Hint } from './ui/tooltip';
import { useFeedback } from './ui/feedback';
import { Alert } from './ui/alert';

const NodeUsagePlot = lazy(() => import('./NodeUsagePlot').then((m) => ({ default: m.NodeUsagePlot })));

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
  const actions = useRowActions(onRefresh);
  const [blocked, setBlocked] = useState<{ node: string; ids: string[] }>();
  const remove = async (id: string) => {
    setBlocked(undefined);
    try {
      await api.deleteNode(id);
    } catch (err) {
      if (!(err instanceof ApiError && err.status === 409 && err.jobIds.length)) throw err;
      setBlocked({ node: id, ids: err.jobIds });
    }
  };
  const [expandedUsage, setExpandedUsage] = useState<Record<string, boolean>>({});

  const addNodeButton = (
    <Button
      size="sm"
      onClick={() => {
        setEditingNode(null);
        setModalOpen(true);
      }}
    >
      <Plus className="h-3.5 w-3.5" />
      {t.nodes.addNode}
    </Button>
  );

  return (
    <div className="flex h-full min-h-0 flex-col gap-3">
      <div className="min-h-0 flex-1 overflow-y-auto">
        {nodes.length > 0 && <ClusterOverview nodes={nodes} action={addNodeButton} />}
        {nodes.length === 0 ? (
          <EmptyState title={t.nodes.emptyTitle} description={t.nodes.emptyDesc}>{addNodeButton}</EmptyState>
        ) : (
          <div className="grid grid-cols-1 gap-4 pb-2 lg:grid-cols-2">
            {nodes.map((node) => {
              const isOnline = node.status === 'online';
              const busy = actions.busy.has(node.id);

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

                      <div className="flex flex-wrap items-center gap-1 pointer-coarse:[&>button]:min-h-10 pointer-coarse:[&>button]:min-w-10">
                        {!isOnline && node.status !== 'starting' && (
                          <Button
                            size="sm"
                            variant="outline"
                            disabled={busy}
                            onClick={() => actions.run(node.id, () => api.startNode(node.id))}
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
                            onConfirm={() => actions.run(node.id, () => api.stopNode(node.id))}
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
                            onClick={() => actions.run(node.id, () => api.resumeNode(node.id))}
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
                            onClick={() => actions.run(node.id, () => api.pauseNode(node.id))}
                          >
                            <Pause className="h-3 w-3" />
                            {t.nodes.pause}
                          </Button>
                        )}

                        {!node.is_default && (
                          <Hint text={t.nodes.setDefaultTooltip}>
                            <Button
                              size="icon-sm"
                              aria-label={t.nodes.setDefaultTooltip}
                              variant="ghost"
                              disabled={busy}
                              onClick={() => actions.run(node.id, () => api.setDefaultNode(node.id))}
                            >
                              <Star className="h-3.5 w-3.5" />
                            </Button>
                          </Hint>
                        )}

                        <Hint text={t.nodes.editTooltip}>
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
                        </Hint>

                        <Hint text={t.nodes.deleteTooltip}>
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
                              if (ok) actions.run(node.id, () => remove(node.id));
                            }}
                            className="hover:bg-[var(--danger-soft)] hover:text-[var(--danger-text)]"
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </Button>
                        </Hint>
                      </div>
                    </div>

                    {blocked?.node === node.id && (
                      <Alert tone="warning" className="mt-2.5">
                        <p>{t.nodes.deleteBusy}</p>
                        <div className="flex flex-wrap gap-1">
                          {blocked.ids.map((id) => (
                            <Button key={id} size="sm" variant="outline" onClick={() => onOpenJob?.(id)}>{id}</Button>
                          ))}
                          <Button size="sm" variant="ghost" onClick={() => setBlocked(undefined)}>{t.common.close}</Button>
                        </div>
                      </Alert>
                    )}
                    {node.last_error && (
                      <Alert tone="danger" className="mt-2.5 [overflow-wrap:anywhere] px-2.5 py-1.5 font-mono text-[11px]">
                        {node.last_error}
                      </Alert>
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
                      {node.effective_disk_min_free_gb !== undefined && (
                        <div className="flex justify-between gap-2 text-xs text-[var(--text-secondary)]">
                          <span>{t.settings.diskMinimum} · {node.disk_guard_min_free_gb ? t.nodes.diskCustom : t.nodes.diskInherited}</span>
                          <span className="shrink-0 font-mono">{node.effective_disk_min_free_gb} GiB</span>
                        </div>
                      )}
                      {node.disk_spaces?.map((d, i) => {
                        if (d.unavailable || d.low) {
                          return (
                            <Alert key={i} tone={d.low ? 'danger' : 'warning'} className="[overflow-wrap:anywhere]">
                              <span className="font-mono">{d.path}</span> · {d.unavailable
                                ? t.nodes.diskUnavailable
                                : d.free_gb.toFixed(2) + ' GiB · ' + t.nodes.diskLow}
                            </Alert>
                          );
                        }
                        return node.extra_disk_paths?.includes(d.path) && (
                          <div key={i} className="flex justify-between gap-2 text-xs text-[var(--text-secondary)]">
                            <span className="font-mono [overflow-wrap:anywhere]">{d.path}</span>
                            <span className="shrink-0">{t.nodes.diskAvailable} {d.free_gb.toFixed(1)} GiB</span>
                          </div>
                        );
                      })}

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

      {modalOpen && (
        <NodeModal
          key={editingNode?.id ?? 'new'}
          open={modalOpen}
          editingNode={editingNode}
          onClose={() => setModalOpen(false)}
          onSaved={onRefresh}
        />
      )}
    </div>
  );
}
