import { useEffect, useMemo, useRef, useState } from 'react';
import { ArrowLeft, ChevronRight, Folder, Layers } from 'lucide-react';
import { interpolate, useI18n } from '../../i18n';
import { formatStorage } from '../../storage';
import {
  buildStorageTreemap,
  resolveTreemapPath,
  squarify,
  type TreemapCategory,
  type TreemapNode,
  type TreemapScope,
} from '../../treemap';
import type { StorageSnapshot } from '../../types';
import { Button } from '../ui/button';

interface Props {
  snapshot: StorageSnapshot;
  scope: TreemapScope;
  onScopeChange: (scope: TreemapScope) => void;
  path: string[];
  onPathChange: (path: string[]) => void;
  onFocusNode?: (node: TreemapNode) => void;
  onOpenJob?: (jobId: string) => void;
  onOpenResource?: (location: { scope: 'project' | 'shared'; parts: string[] }) => void;
}

const CATEGORY_SHADES: Record<TreemapCategory, readonly string[]> = {
  jobs: [
    'bg-blue-500/85 text-white border-blue-700/35',
    'bg-blue-600/80 text-white border-blue-800/35',
    'bg-sky-600/80 text-white border-sky-800/35',
    'bg-indigo-500/80 text-white border-indigo-700/35',
  ],
  project: [
    'bg-teal-600/85 text-white border-teal-800/35',
    'bg-emerald-600/80 text-white border-emerald-800/35',
    'bg-cyan-600/80 text-white border-cyan-800/35',
    'bg-teal-500/80 text-white border-teal-700/35',
  ],
  shared: [
    'bg-violet-600/85 text-white border-violet-800/35',
    'bg-purple-600/80 text-white border-purple-800/35',
    'bg-fuchsia-600/75 text-white border-fuchsia-800/35',
    'bg-violet-500/80 text-white border-violet-700/35',
  ],
  external: [
    'bg-amber-600/85 text-white border-amber-800/35',
    'bg-orange-600/80 text-white border-orange-800/35',
    'bg-amber-500/85 text-white border-amber-700/35',
    'bg-yellow-600/80 text-white border-yellow-800/35',
  ],
  logs: [
    'bg-sky-600/85 text-white border-sky-800/35',
    'bg-blue-500/80 text-white border-blue-700/35',
    'bg-cyan-600/80 text-white border-cyan-800/35',
  ],
  artifacts: [
    'bg-indigo-600/85 text-white border-indigo-800/35',
    'bg-violet-600/80 text-white border-violet-800/35',
    'bg-blue-600/80 text-white border-blue-800/35',
  ],
};

const GROUP_HEADER_CLASS: Record<TreemapCategory, string> = {
  jobs: 'bg-blue-500/18 text-[var(--text-primary)] border-blue-500/35',
  project: 'bg-teal-500/18 text-[var(--text-primary)] border-teal-500/35',
  shared: 'bg-violet-500/18 text-[var(--text-primary)] border-violet-500/35',
  external: 'bg-amber-500/18 text-[var(--text-primary)] border-amber-500/35',
  logs: 'bg-sky-500/18 text-[var(--text-primary)] border-sky-500/35',
  artifacts: 'bg-indigo-500/18 text-[var(--text-primary)] border-indigo-500/35',
};

const GROUP_DOT_CLASS: Record<TreemapCategory, string> = {
  jobs: 'bg-blue-500',
  project: 'bg-teal-500',
  shared: 'bg-violet-500',
  external: 'bg-amber-500',
  logs: 'bg-sky-500',
  artifacts: 'bg-indigo-500',
};

function tileColor(node: TreemapNode, index: number): string {
  const palette = CATEGORY_SHADES[node.category];
  const base = palette[index % palette.length];
  return node.archived ? `${base} opacity-75` : base;
}

function shareText(bytes: number, total: number): string {
  if (total <= 0) return '0%';
  const pct = (bytes / total) * 100;
  if (pct >= 10) return `${pct.toFixed(1)}%`;
  if (pct >= 0.1) return `${pct.toFixed(1)}%`;
  return '<0.1%';
}

export function StorageTreemap({
  snapshot,
  scope,
  onScopeChange,
  path,
  onPathChange,
  onFocusNode,
  onOpenJob,
  onOpenResource,
}: Props) {
  const { t } = useI18n();
  const s = t.storage;
  const containerRef = useRef<HTMLDivElement>(null);
  const [size, setSize] = useState({ width: 0, height: 0 });
  const [hovered, setHovered] = useState<{ node: TreemapNode; parentBytes: number; crumb: string } | null>(null);

  useEffect(() => {
    const el = containerRef.current;
    if (!el) return;
    const update = () => setSize({ width: el.clientWidth, height: el.clientHeight });
    update();
    const observer = new ResizeObserver(update);
    observer.observe(el);
    return () => observer.disconnect();
  }, []);

  const labels = useMemo(() => ({
    managed: s.treemapAll,
    controller: s.controller,
    outputs: s.outputs,
    resources: s.resourcesGroup,
    project: s.project,
    shared: s.shared,
    external: s.external,
    logs: s.logs,
    artifacts: s.artifacts,
    unnamed: s.unnamed,
    other: (n: number) => interpolate(s.treemapOther, { n }),
  }), [s]);

  const root = useMemo(() => buildStorageTreemap(snapshot, scope, labels), [snapshot, scope, labels]);
  const trail = useMemo(() => resolveTreemapPath(root, path), [root, path]);
  const current = trail[trail.length - 1];
  const children = current.children ?? [];

  const rects = useMemo(
    () => squarify(children, (n) => n.bytes, { x: 0, y: 0, width: size.width, height: size.height }),
    [children, size.width, size.height],
  );

  function handleActivate(node: TreemapNode, extraParentIds: string[] = []) {
    if (node.children?.length) {
      const basePath = trail.slice(1).map((n) => n.id);
      onPathChange([...basePath, ...extraParentIds, node.id]);
      onFocusNode?.(node);
      return;
    }
    if (node.jobId && onOpenJob) {
      onOpenJob(node.jobId);
      return;
    }
    if (node.resourceLocation && onOpenResource) {
      onOpenResource(node.resourceLocation);
    }
  }

  function actionHint(node: TreemapNode): string {
    if (node.children?.length) return s.treemapDrill;
    if (node.jobId && onOpenJob) return s.treemapOpenJob;
    if (node.resourceLocation && onOpenResource) return s.treemapOpenResource;
    return '';
  }

  const scopePills: { value: TreemapScope; label: string; disabled?: boolean }[] = snapshot.node
    ? [
        { value: 'managed', label: s.treemapAll },
        { value: 'outputs', label: s.outputs },
        { value: 'resources', label: s.resourcesGroup },
        { value: 'external', label: s.external, disabled: !snapshot.external_scanned },
      ]
    : [];

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex min-w-0 flex-wrap items-center gap-1 text-xs">
          {trail.length > 1 && (
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label={s.treemapBack}
              onClick={() => onPathChange(trail.slice(1, -1).map((n) => n.id))}
            >
              <ArrowLeft className="size-3.5" />
            </Button>
          )}
          <nav aria-label={s.treemapTitle} className="flex min-w-0 flex-wrap items-center">
            {trail.map((node, i) => (
              <span key={node.id} className="inline-flex min-w-0 items-center gap-0.5">
                {i > 0 && <ChevronRight className="size-3 shrink-0 text-[var(--text-muted)]" />}
                {i === trail.length - 1 ? (
                  <span className="px-1 font-semibold text-[var(--text-primary)]">
                    {node.label}
                    {node.bytes > 0 && (
                      <span className="ml-1.5 font-normal tabular-nums text-[var(--text-muted)]">
                        {formatStorage({ bytes: node.bytes, incomplete: !!node.incomplete })}
                      </span>
                    )}
                  </span>
                ) : (
                  <Button
                    variant="ghost"
                    size="xs"
                    className="h-6 px-1 text-xs text-[var(--text-secondary)]"
                    onClick={() => onPathChange(trail.slice(1, i + 1).map((n) => n.id))}
                  >
                    {node.label}
                  </Button>
                )}
              </span>
            ))}
          </nav>
        </div>

        {scopePills.length > 0 && (
          <div role="group" aria-label={s.treemapTitle} className="flex flex-wrap items-center gap-1 rounded-lg bg-[var(--bg-subtle)] p-0.5">
            {scopePills.map((pill) => (
              <button
                key={pill.value}
                type="button"
                disabled={pill.disabled}
                aria-pressed={scope === pill.value}
                onClick={() => {
                  onScopeChange(pill.value);
                  onPathChange([]);
                }}
                className="cursor-pointer rounded-md px-2 py-1 text-[11px] font-medium text-[var(--text-secondary)] transition-colors hover:text-[var(--text-primary)] disabled:cursor-not-allowed disabled:opacity-40 aria-pressed:bg-[var(--bg-surface)] aria-pressed:text-[var(--text-primary)] aria-pressed:shadow-xs"
              >
                {pill.label}
              </button>
            ))}
          </div>
        )}
      </div>

      <div
        ref={containerRef}
        onMouseLeave={() => setHovered(null)}
        className="relative h-[190px] w-full overflow-hidden rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-subtle)]/70 select-none @min-[700px]:h-[220px]"
      >
        {!children.length || current.bytes <= 0 ? (
          <div className="flex h-full flex-col items-center justify-center gap-1.5 px-4 text-center text-xs text-[var(--text-muted)]">
            <Layers className="size-5 opacity-60" />
            <span>{s.treemapEmpty}</span>
          </div>
        ) : (
          rects.map((rect, idx) => {
            const node = rect.item;
            const nested = !!node.children?.length && rect.width >= 92 && rect.height >= 54;
            const pad = 2;
            const left = rect.x + pad / 2;
            const top = rect.y + pad / 2;
            const width = Math.max(0, rect.width - pad);
            const height = Math.max(0, rect.height - pad);

            if (nested && node.children) {
              const headerH = 22;
              const innerW = Math.max(0, width - 4);
              const innerH = Math.max(0, height - headerH - 3);
              const innerRects = squarify(node.children, (c) => c.bytes, { x: 0, y: 0, width: innerW, height: innerH });

              return (
                <div
                  key={node.id}
                  style={{ left, top, width, height }}
                  className={`absolute overflow-hidden rounded-md border ${GROUP_HEADER_CLASS[node.category]}`}
                >
                  <button
                    type="button"
                    onClick={() => handleActivate(node)}
                    onMouseEnter={() => setHovered({ node, parentBytes: current.bytes, crumb: node.label })}
                    className="flex h-[22px] w-full cursor-pointer items-center gap-1.5 overflow-hidden px-1.5 text-left text-[11px] font-medium hover:brightness-95"
                  >
                    <span className={`size-1.5 shrink-0 rounded-full ${GROUP_DOT_CLASS[node.category]}`} />
                    <span className="min-w-0 truncate">{node.label}</span>
                    {width >= 160 && (
                      <span className="ml-auto shrink-0 text-[10px] tabular-nums opacity-80">
                        {formatStorage({ bytes: node.bytes, incomplete: !!node.incomplete })}
                      </span>
                    )}
                  </button>
                  <div className="relative mx-[2px]" style={{ width: innerW, height: innerH }}>
                    {innerRects.map((childRect, cIdx) => {
                      const child = childRect.item;
                      const cPad = 1.5;
                      const cw = Math.max(0, childRect.width - cPad);
                      const ch = Math.max(0, childRect.height - cPad);
                      const showLabel = cw >= 52 && ch >= 24;
                      const showSize = cw >= 62 && ch >= 40;
                      return (
                        <button
                          key={child.id}
                          type="button"
                          onClick={() => handleActivate(child, [node.id])}
                          onMouseEnter={() =>
                            setHovered({
                              node: child,
                              parentBytes: node.bytes,
                              crumb: `${node.label} / ${child.label}`,
                            })
                          }
                          style={{
                            left: childRect.x + cPad / 2,
                            top: childRect.y + cPad / 2,
                            width: cw,
                            height: ch,
                          }}
                          className={`absolute flex cursor-pointer flex-col justify-between overflow-hidden rounded-[3px] border p-1 text-left transition-[filter,box-shadow] hover:z-10 hover:brightness-110 hover:ring-1 hover:ring-white/80 ${tileColor(child, cIdx)}`}
                        >
                          {showLabel && (
                            <span className="flex items-center gap-1 truncate text-[11px] font-medium leading-tight drop-shadow-[0_1px_1px_rgba(0,0,0,0.35)]">
                              {child.isDir && cw >= 78 && <Folder className="size-3 shrink-0 opacity-85" />}
                              <span className="truncate">{child.label}</span>
                            </span>
                          )}
                          {showSize && (
                            <span className="truncate text-[10px] tabular-nums opacity-90 drop-shadow-[0_1px_1px_rgba(0,0,0,0.35)]">
                              {formatStorage({ bytes: child.bytes, incomplete: !!child.incomplete })} · {shareText(child.bytes, current.bytes)}
                            </span>
                          )}
                        </button>
                      );
                    })}
                  </div>
                </div>
              );
            }

            const showLabel = width >= 48 && height >= 24;
            const showSize = width >= 62 && height >= 42;
            return (
              <button
                key={node.id}
                type="button"
                onClick={() => handleActivate(node)}
                onMouseEnter={() => setHovered({ node, parentBytes: current.bytes, crumb: node.label })}
                style={{ left, top, width, height }}
                className={`absolute flex cursor-pointer flex-col justify-between overflow-hidden rounded-md border p-1.5 text-left transition-[filter,box-shadow] hover:z-10 hover:brightness-110 hover:ring-1 hover:ring-white/80 ${tileColor(node, idx)}`}
              >
                {showLabel && (
                  <span className="flex items-center gap-1 truncate text-[11px] font-medium leading-tight drop-shadow-[0_1px_1px_rgba(0,0,0,0.35)]">
                    {node.isDir && width >= 78 && <Folder className="size-3 shrink-0 opacity-85" />}
                    <span className="truncate">{node.label}</span>
                  </span>
                )}
                {showSize && (
                  <span className="truncate text-[10px] tabular-nums opacity-90 drop-shadow-[0_1px_1px_rgba(0,0,0,0.35)]">
                    {formatStorage({ bytes: node.bytes, incomplete: !!node.incomplete })} · {shareText(node.bytes, current.bytes)}
                  </span>
                )}
              </button>
            );
          })
        )}
      </div>

      {/* WizTree-style fixed inspector strip */}
      <div className="flex min-h-6 flex-wrap items-center justify-between gap-x-3 gap-y-1 px-0.5 text-[11px] text-[var(--text-secondary)]">
        {hovered ? (
          <>
            <span className="flex min-w-0 items-center gap-1.5">
              <span className={`size-2 shrink-0 rounded-full ${GROUP_DOT_CLASS[hovered.node.category]}`} />
              <span className="truncate font-medium text-[var(--text-primary)]">{hovered.crumb}</span>
              {hovered.node.subtitle && (
                <span className="truncate font-mono text-[10px] text-[var(--text-muted)]">{hovered.node.subtitle}</span>
              )}
            </span>
            <span className="flex shrink-0 items-center gap-2.5 tabular-nums">
              <strong className="font-semibold text-[var(--text-primary)]">
                {formatStorage({ bytes: hovered.node.bytes, incomplete: !!hovered.node.incomplete })}
              </strong>
              <span className="text-[var(--text-muted)]">
                {shareText(hovered.node.bytes, current.bytes)}
              </span>
              {actionHint(hovered.node) && (
                <span className="text-[var(--accent)]">{actionHint(hovered.node)}</span>
              )}
            </span>
          </>
        ) : (
          <span className="text-[var(--text-muted)]">{s.treemapHint}</span>
        )}
      </div>
    </div>
  );
}
