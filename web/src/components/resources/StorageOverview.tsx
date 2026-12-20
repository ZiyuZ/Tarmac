import { useMemo, useState } from 'react';
import { HardDrive, LoaderCircle, RefreshCw, ScanLine, TriangleAlert } from 'lucide-react';
import { interpolate, useI18n } from '../../i18n';
import { formatStorage, storageIssue, storageSummary } from '../../storage';
import type { TreemapNode, TreemapScope } from '../../treemap';
import type { Node } from '../../types';
import { formatBytes } from '../../utils';
import { Alert } from '../ui/alert';
import { Badge } from '../ui/badge';
import { Button } from '../ui/button';
import { Card } from '../ui/card';
import { Switch } from '../ui/switch';
import { Tabs, TabsList, TabsTrigger } from '../ui/tabs';
import { StorageDetails, type DetailsMode, type ResourceDetailsScope } from './StorageDetails';
import { StorageTreemap } from './StorageTreemap';
import type { NodeStorageState } from './useNodeStorage';

interface Props {
  node?: Node;
  storage: NodeStorageState;
  onOpenJob?: (jobId: string) => void;
  onOpenResource?: (location: { scope: 'project' | 'shared'; parts: string[] }) => void;
}

export function StorageOverview({ node, storage, onOpenJob, onOpenResource }: Props) {
  const { t, lang } = useI18n();
  const s = t.storage;
  const { snapshot, scanning, failure, available, canExternal, includeExternal, setIncludeExternal, toggleScan } = storage;

  const [treemapScope, setTreemapScope] = useState<TreemapScope>('managed');
  const [treemapPath, setTreemapPath] = useState<string[]>([]);
  const [detailsMode, setDetailsMode] = useState<DetailsMode>('outputs');
  const [resourceScope, setResourceScope] = useState<ResourceDetailsScope>('project');

  const summary = useMemo(() => (snapshot ? storageSummary(snapshot) : null), [snapshot]);

  const stamp = snapshot?.scanned_at
    ? new Date(snapshot.scanned_at * 1000).toLocaleString(lang, { dateStyle: 'medium', timeStyle: 'short' })
    : undefined;

  const freeDiskBytes = node && node.status === 'online' && (node.disk_free_gb ?? 0) > 0
    ? (node.disk_free_gb ?? 0) * 1024 * 1024 * 1024
    : 0;

  const Icon = scanning ? LoaderCircle : snapshot ? RefreshCw : ScanLine;

  function focusCategory(key: 'jobs' | 'project' | 'shared' | 'external') {
    if (key === 'jobs') {
      setDetailsMode('outputs');
      setTreemapScope('outputs');
      setTreemapPath([]);
      return;
    }
    setDetailsMode('resources');
    setResourceScope(key);
    if (key === 'external') {
      if (snapshot?.external_scanned) {
        setTreemapScope('external');
        setTreemapPath([]);
      }
      return;
    }
    setTreemapScope('resources');
    setTreemapPath([key === 'project' ? 'res/project' : 'res/shared']);
  }

  function handleTreemapFocus(target: TreemapNode) {
    if (target.section === 'outputs') {
      setDetailsMode('outputs');
    } else if (target.section === 'resources') {
      setDetailsMode('resources');
      if (target.resourceScope) setResourceScope(target.resourceScope);
    }
  }

  return (
    <div className="space-y-3">
      {/* Top Total Storage Summary Card */}
      <Card className="space-y-3 px-4 py-3" aria-label={s.title}>
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0 space-y-1">
            <div className="flex flex-wrap items-center gap-2">
              <span className="inline-flex items-center gap-1.5 text-xs font-medium text-[var(--text-secondary)]">
                <HardDrive className="size-3.5" />
                {node ? s.managed : s.controller}
              </span>
              {summary && (
                <strong className="text-lg font-semibold leading-none tabular-nums">
                  {formatStorage(summary.total)}
                </strong>
              )}
              {freeDiskBytes > 0 && (
                <Badge variant="muted" className="text-[11px] font-normal text-[var(--text-secondary)] tabular-nums">
                  {interpolate(s.diskFree, { free: formatBytes(freeDiskBytes) })}
                </Badge>
              )}
              {snapshot?.stale && (
                <Badge variant="warning" className="text-[11px] font-normal">
                  {s.stale}
                </Badge>
              )}
            </div>
            <p className="text-[11px] text-[var(--text-muted)]">
              {scanning
                ? s.scanning
                : snapshot === undefined
                  ? t.app.loading
                  : snapshot
                    ? interpolate(s.scanned, { time: stamp ?? s.unknown })
                    : available
                      ? s.noScan
                      : s.offline}
            </p>
          </div>

          <div className="flex flex-wrap items-center gap-3">
            {canExternal && (
              <label className="inline-flex cursor-pointer items-center gap-2 text-xs text-[var(--text-secondary)]">
                <Switch
                  checked={includeExternal}
                  disabled={!available || scanning}
                  onCheckedChange={setIncludeExternal}
                />
                {s.externalOption}
              </label>
            )}
            <Button
              variant={snapshot?.stale ? 'default' : 'outline'}
              size="sm"
              disabled={!scanning && (!available || snapshot === undefined)}
              onClick={toggleScan}
            >
              <Icon className={`size-3.5 ${scanning ? 'motion-safe:animate-spin' : ''}`} />
              {scanning ? s.cancel : snapshot ? s.refresh : s.scan}
            </Button>
          </div>
        </div>

        {failure && <Alert className="[overflow-wrap:anywhere]">{failure}</Alert>}

        {summary && snapshot && (
          <SummaryBreakdown
            node={node}
            snapshot={snapshot}
            summary={summary}
            activeDetails={detailsMode}
            activeResourceScope={resourceScope}
            onSelect={focusCategory}
          />
        )}

        {!!summary?.issues.length && (
          <details className="rounded-lg border border-[var(--warning-border)] bg-[var(--warning-soft)] px-3 py-2 text-xs text-[var(--warning-text)]">
            <summary className="cursor-pointer">
              <TriangleAlert className="mx-1 inline size-3.5" />
              {s.partial} · {summary.issues.length}
            </summary>
            <ul className="mt-2 list-disc space-y-1 pl-5 [overflow-wrap:anywhere]">
              {summary.issues.map((issue, i) => (
                <li key={i}>
                  {'scope' in issue ? s[issue.scope] : issue.name} · {storageIssue(issue.error, s)}
                </li>
              ))}
            </ul>
          </details>
        )}
      </Card>

      {/* WizTree-style Interactive Treemap Panel */}
      {snapshot && (
        <Card className="px-4 py-3">
          <StorageTreemap
            snapshot={snapshot}
            scope={treemapScope}
            onScopeChange={(next) => {
              setTreemapScope(next);
              if (next === 'outputs') setDetailsMode('outputs');
              else if (next === 'resources') setDetailsMode('resources');
              else if (next === 'external') {
                setDetailsMode('resources');
                setResourceScope('external');
              }
            }}
            path={treemapPath}
            onPathChange={setTreemapPath}
            onFocusNode={handleTreemapFocus}
            onOpenJob={onOpenJob}
            onOpenResource={onOpenResource}
          />
        </Card>
      )}

      {/* Separated Outputs vs Resources Detail Tree */}
      {snapshot && (
        <div className="space-y-2.5">
          {snapshot.node && (
            <div className="flex flex-wrap items-center justify-between gap-2">
              <Tabs
                value={detailsMode}
                onValueChange={(v) => setDetailsMode(v as DetailsMode)}
              >
                <TabsList>
                  <TabsTrigger value="outputs" className="gap-1.5">
                    <span className="size-2 rounded-full bg-blue-500" />
                    {s.outputs}
                  </TabsTrigger>
                  <TabsTrigger value="resources" className="gap-1.5">
                    <span className="size-2 rounded-full bg-teal-500" />
                    {s.resourcesGroup}
                  </TabsTrigger>
                </TabsList>
              </Tabs>
            </div>
          )}

          <StorageDetails
            mode={snapshot.node ? detailsMode : 'outputs'}
            resourceScope={resourceScope}
            onResourceScopeChange={setResourceScope}
            snapshot={snapshot}
            canExternal={canExternal}
            onOpenJob={onOpenJob}
            onOpenResource={onOpenResource}
          />
        </div>
      )}
    </div>
  );
}

function SummaryBreakdown({
  node,
  snapshot,
  summary,
  activeDetails,
  activeResourceScope,
  onSelect,
}: {
  node?: Node;
  snapshot: NonNullable<NodeStorageState['snapshot']>;
  summary: ReturnType<typeof storageSummary>;
  activeDetails: DetailsMode;
  activeResourceScope: ResourceDetailsScope;
  onSelect: (key: 'jobs' | 'project' | 'shared' | 'external') => void;
}) {
  const { t } = useI18n();
  const s = t.storage;
  const { sections, logs, artifacts, total } = summary;

  if (!node) {
    const parts = [
      { label: s.logs, color: 'bg-sky-500', value: { bytes: logs, incomplete: total.incomplete } },
      { label: s.artifacts, color: 'bg-indigo-500', value: { bytes: artifacts, incomplete: total.incomplete } },
    ];
    return (
      <div className="space-y-2">
        <div className="flex h-2 overflow-hidden rounded-full bg-[var(--bg-subtle)]" aria-hidden="true">
          {total.bytes > 0 && parts.map((p, i) => (
            <div key={i} style={{ width: `${(100 * p.value.bytes) / total.bytes}%` }} className={p.color} />
          ))}
        </div>
        <div className="flex flex-wrap gap-x-5 gap-y-1 text-xs">
          {parts.map((p, i) => (
            <span key={i} className="inline-flex items-center gap-1.5">
              <span className={`size-2 rounded-full ${p.color}`} />
              <span className="text-[var(--text-secondary)]">{p.label}</span>
              <strong className="font-semibold tabular-nums">{formatStorage(p.value)}</strong>
            </span>
          ))}
        </div>
      </div>
    );
  }

  const managedBars = [
    { key: 'jobs' as const, color: 'bg-blue-500', value: sections.jobs },
    { key: 'project' as const, color: 'bg-teal-500', value: sections.project },
    { key: 'shared' as const, color: 'bg-violet-500', value: sections.shared },
  ];

  const cards = [
    {
      key: 'jobs' as const,
      dot: 'bg-blue-500',
      label: s.outputs,
      amount: formatStorage(sections.jobs),
      active: activeDetails === 'outputs',
      excluded: false,
    },
    {
      key: 'project' as const,
      dot: 'bg-teal-500',
      label: s.project,
      amount: formatStorage(sections.project),
      active: activeDetails === 'resources' && activeResourceScope === 'project',
      excluded: false,
    },
    {
      key: 'shared' as const,
      dot: 'bg-violet-500',
      label: s.shared,
      amount: formatStorage(sections.shared),
      active: activeDetails === 'resources' && activeResourceScope === 'shared',
      excluded: false,
    },
    {
      key: 'external' as const,
      dot: 'bg-amber-500',
      label: s.external,
      amount: snapshot.external_scanned ? formatStorage(sections.external) : s.notScanned,
      active: activeDetails === 'resources' && activeResourceScope === 'external',
      excluded: true,
    },
  ];

  return (
    <div className="space-y-2.5">
      <div className="flex h-2 overflow-hidden rounded-full bg-[var(--bg-subtle)]" aria-hidden="true">
        {total.bytes > 0 && managedBars.map((bar) => (
          <div
            key={bar.key}
            style={{ width: `${(100 * bar.value.bytes) / total.bytes}%` }}
            className={bar.color}
          />
        ))}
      </div>
      <div className="grid grid-cols-2 gap-2 @min-[620px]:grid-cols-4">
        {cards.map((card) => (
          <button
            key={card.key}
            type="button"
            aria-pressed={card.active}
            onClick={() => onSelect(card.key)}
            className={`cursor-pointer rounded-lg border px-2.5 py-2 text-left text-xs transition-colors hover:bg-[var(--bg-hover)] ${
              card.active
                ? 'border-[var(--accent)]/50 bg-[var(--bg-subtle)]'
                : card.excluded
                  ? 'border-dashed border-[var(--border-hairline)] bg-transparent'
                  : 'border-[var(--border-hairline)]/60 bg-transparent'
            }`}
          >
            <span className="flex flex-wrap items-center gap-x-1.5 text-[11px] text-[var(--text-secondary)]">
              <span className={`size-2 rounded-full ${card.dot}`} />
              <span>{card.label}</span>
              {card.excluded && (
                <span className="text-[10px] text-[var(--text-muted)]">· {s.excluded}</span>
              )}
            </span>
            <span className="mt-1 block text-sm font-semibold tabular-nums text-[var(--text-primary)]">
              {card.amount}
            </span>
          </button>
        ))}
      </div>
    </div>
  );
}
