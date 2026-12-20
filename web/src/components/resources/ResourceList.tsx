import { useMemo, useState } from 'react';
import { Copy, Download, Ellipsis, File, Folder, FolderOpen, Link2, Pencil, Trash2, TriangleAlert, Unlink } from 'lucide-react';
import { interpolate, useI18n } from '../../i18n';
import { resourceExpression, resourceURL, type ExternalResource, type ResourceEntry, type ResourceLocation, type ResourceRow } from '../../resources';
import { formatStorage, lookupCachedRowSize, storageIssue } from '../../storage';
import type { StorageSnapshot } from '../../types';
import { formatBytes } from '../../utils';
import { Button } from '../ui/button';
import { Popover, PopoverContent, PopoverTrigger } from '../ui/popover';
import { Hint } from '../ui/tooltip';

interface ReferenceActions {
  onEdit: (entry: ExternalResource) => void;
  onUnregister: (entry: ExternalResource) => void;
  onDeleteSource?: (entry: ExternalResource) => void;
}

interface Props extends ReferenceActions {
  location: ResourceLocation;
  rows: ResourceRow[];
  filtered: boolean;
  sizes: boolean;
  snapshot?: StorageSnapshot | null;
  disabled: boolean;
  refsDisabled: boolean;
  onEnter: (target: ResourceLocation) => void;
  onCopy: (expression: string) => void;
  onDelete: (target: ResourceLocation, entry: ResourceEntry) => void;
}

interface RowSizeInfo {
  bytes?: number;
  incomplete?: boolean;
  externalBytes?: number;
  externalIncomplete?: boolean;
  error?: string;
  notScanned?: boolean;
}

export function ResourceList({
  location,
  rows,
  filtered,
  sizes,
  snapshot,
  disabled,
  refsDisabled,
  onEnter,
  onCopy,
  onDelete,
  ...actions
}: Props) {
  const { t, lang } = useI18n();
  const r = t.resources;
  const s = t.storage;
  const projects = location.scope === 'project' && !location.parts.length;
  const formatter = new Intl.DateTimeFormat(lang, { dateStyle: 'short', timeStyle: 'short' });

  const rowSizes = useMemo(() => {
    const map = new Map<string, RowSizeInfo>();
    let maxBytes = 0;
    for (const row of rows) {
      const key = (row.reference ? 'ref:' : 'file:') + row.name;
      const folder = projects || row.managed?.is_dir;
      let info: RowSizeInfo = {};

      if (row.reference) {
        const cached = lookupCachedRowSize(snapshot, location, row);
        if (cached) {
          info = { bytes: cached.bytes, incomplete: cached.incomplete, error: cached.error };
        } else if (snapshot && !snapshot.external_scanned) {
          info = { notScanned: true };
        }
      } else if (row.managed) {
        if (!folder || sizes) {
          info = { bytes: row.managed.size };
        } else {
          const cached = lookupCachedRowSize(snapshot, location, row);
          if (cached) {
            info = {
              bytes: cached.bytes,
              incomplete: cached.incomplete,
              externalBytes: cached.externalBytes,
              externalIncomplete: cached.externalIncomplete,
              error: cached.error,
            };
          }
        }
      } else if (projects) {
        // Reference-only project row (no managed directory on worker)
        const cached = lookupCachedRowSize(snapshot, location, row);
        if (cached) {
          info = {
            externalBytes: cached.externalBytes,
            externalIncomplete: cached.externalIncomplete,
          };
        }
      }

      if (info.bytes !== undefined && info.bytes > maxBytes) maxBytes = info.bytes;
      map.set(key, info);
    }
    return { map, maxBytes };
  }, [rows, projects, sizes, snapshot, location]);

  if (!rows.length) {
    return (
      <div className="flex flex-col items-center gap-2 px-4 py-12 text-center text-xs text-[var(--text-muted)]">
        <FolderOpen className="size-6" />
        {filtered ? r.noMatches : projects ? r.emptyProjects : t.jobDetail.noFiles}
      </div>
    );
  }

  const columns = projects ? 'grid-cols-1' : 'grid-cols-[minmax(0,1fr)_auto]';
  const grid = columns + ' items-center gap-x-2 px-3 @min-[550px]:grid-cols-[minmax(0,1fr)_8.5rem_10rem_6rem] @min-[550px]:px-4';

  return (
    <div className="divide-y divide-[var(--border-hairline)]">
      <div className={`${grid} hidden bg-[var(--bg-subtle)]/60 py-2 text-[11px] font-medium text-[var(--text-muted)] @min-[550px]:grid`}>
        <span>{r.name}</span>
        <span className="text-right">{r.size}</span>
        <span className="text-right">{r.modified}</span>
      </div>
      {rows.map((row) => {
        const { name, managed, reference } = row;
        const key = (reference ? 'ref:' : 'file:') + name;
        const sizeInfo = rowSizes.map.get(key) ?? {};
        const folder = projects || managed?.is_dir;
        const target = { ...location, parts: [...location.parts, name] };
        const copy = reference ? r.copyPath : r.copy;
        const Icon = reference ? Link2 : folder ? Folder : File;
        const barPct =
          sizeInfo.bytes !== undefined && rowSizes.maxBytes > 0 && sizeInfo.bytes > 0
            ? Math.max(3, (sizeInfo.bytes / rowSizes.maxBytes) * 100)
            : 0;
        const barColor = reference
          ? 'bg-amber-500/60'
          : location.scope === 'shared'
            ? 'bg-violet-500/55'
            : 'bg-teal-500/55';

        const sizeCell = (
          <div className="flex flex-col items-end gap-0.5 tabular-nums">
            {sizeInfo.bytes !== undefined ? (
              <>
                <span className={`inline-flex items-center gap-1 ${sizeInfo.incomplete ? 'text-[var(--warning-text)]' : 'text-[var(--text-primary)]'}`}>
                  {sizeInfo.error && (
                    <Hint text={storageIssue(sizeInfo.error, s)}>
                      <TriangleAlert className="size-3 shrink-0" />
                    </Hint>
                  )}
                  {sizeInfo.incomplete ? formatStorage({ bytes: sizeInfo.bytes, incomplete: true }) : formatBytes(sizeInfo.bytes)}
                </span>
                {barPct > 0 && (
                  <div className="hidden h-1 w-16 overflow-hidden rounded-full bg-[var(--bg-subtle)] @min-[550px]:block">
                    <div className={`h-full rounded-full ${barColor}`} style={{ width: `${barPct}%` }} />
                  </div>
                )}
              </>
            ) : sizeInfo.notScanned ? (
              <span className="text-[11px] text-[var(--text-muted)]">{s.notScanned}</span>
            ) : !projects ? (
              <span className="text-[var(--text-muted)]">-</span>
            ) : null}
            {projects && sizeInfo.externalBytes !== undefined && (sizeInfo.externalBytes > 0 || sizeInfo.externalIncomplete) && (
              <span className="text-[10px] text-[var(--text-muted)]">
                {interpolate(s.externalSummary, {
                  size: formatStorage({ bytes: sizeInfo.externalBytes, incomplete: !!sizeInfo.externalIncomplete }),
                })}
              </span>
            )}
          </div>
        );

        const label = (
          <span className="flex min-w-0 items-center gap-2 py-1 text-left">
            <Icon className={`size-4 shrink-0 ${folder ? 'text-[var(--accent)]' : 'text-[var(--text-muted)]'}`} />
            <span className="min-w-0 [overflow-wrap:anywhere]">{name}</span>
            {reference && <span className="shrink-0 rounded bg-[var(--bg-subtle)] px-1.5 py-0.5 text-[10px] text-[var(--text-muted)]">{r.reference}</span>}
          </span>
        );

        return (
          <div key={key} className={`${grid} grid py-1.5 text-xs hover:bg-[var(--bg-hover)]/50 @min-[550px]:min-h-11`}>
            {folder ? (
              <Button
                variant="ghost"
                className="h-auto min-w-0 justify-start whitespace-normal px-0 py-0 hover:bg-transparent hover:text-[var(--accent)]"
                disabled={projects ? disabled && refsDisabled : disabled}
                onClick={() => onEnter(target)}
              >
                {label}
              </Button>
            ) : label}

            {reference ? (
              <>
                <code dir="ltr" className="col-span-full row-start-2 whitespace-pre-wrap pl-6 text-[11px] text-[var(--text-secondary)] [overflow-wrap:anywhere] @min-[550px]:col-span-1">
                  {reference.path}
                </code>
                <div className="col-start-1 row-start-3 pl-6 text-[11px] @min-[550px]:col-start-2 @min-[550px]:row-start-1 @min-[550px]:pl-0">
                  {sizeCell}
                </div>
                <span className="hidden text-right text-[var(--text-muted)] @min-[550px]:block">-</span>
              </>
            ) : managed ? (
              <div className="col-start-1 row-start-2 flex flex-wrap items-center gap-x-3 pl-6 text-[11px] tabular-nums text-[var(--text-muted)] @min-[550px]:contents">
                <div className="text-right">{sizeCell}</div>
                <span className="text-right">{formatter.format(managed.mod_time * 1000)}</span>
              </div>
            ) : (
              <div className="col-start-1 row-start-2 flex flex-wrap items-center gap-x-3 pl-6 text-[11px] tabular-nums text-[var(--text-muted)] @min-[550px]:contents">
                <div className="text-right">{sizeCell}</div>
                <span className="hidden text-right @min-[550px]:block">-</span>
              </div>
            )}

            {!projects && (
              <div role="group" aria-label={name} className={`col-start-2 row-start-1 flex justify-end gap-1 @min-[550px]:col-start-4 ${!reference ? '@max-[550px]:row-end-3' : ''}`}>
                <Hint text={copy}>
                  <Button size="icon-sm" variant="ghost" aria-label={copy} onClick={() => onCopy(reference?.path ?? resourceExpression(target))}>
                    <Copy className="size-3.5" />
                  </Button>
                </Hint>
                {reference && <ReferenceMenu {...actions} entry={reference} disabled={refsDisabled} />}
                {managed && !folder && (
                  <Hint text={t.jobDetail.download}>
                    <Button size="icon-sm" variant="ghost" asChild>
                      <a href={resourceURL(target, { download: '1' })} download={name} aria-label={t.jobDetail.download}>
                        <Download className="size-3.5" />
                      </a>
                    </Button>
                  </Hint>
                )}
                {managed && (
                  <Hint text={t.common.delete}>
                    <Button
                      size="icon-sm"
                      variant="ghost"
                      aria-label={t.common.delete}
                      disabled={disabled || !managed.token}
                      onClick={() => onDelete(target, managed)}
                      className="hover:text-[var(--danger-text)]"
                    >
                      <Trash2 className="size-3.5" />
                    </Button>
                  </Hint>
                )}
              </div>
            )}
          </div>
        );
      })}
    </div>
  );
}

function ReferenceMenu({ entry, disabled, onEdit, onUnregister, onDeleteSource }: ReferenceActions & {
  entry: ExternalResource; disabled: boolean;
}) {
  const { t } = useI18n();
  const r = t.resources;
  const [open, setOpen] = useState(false);
  function run(action: (entry: ExternalResource) => void) {
    setOpen(false);
    action(entry);
  }
  return (
    <Popover open={open && !disabled} onOpenChange={setOpen}>
      <Hint text={r.actions}>
        <PopoverTrigger asChild>
          <Button size="icon-sm" variant="ghost" aria-label={r.actions} disabled={disabled}>
            <Ellipsis className="size-4" />
          </Button>
        </PopoverTrigger>
      </Hint>
      <PopoverContent className="flex w-44 flex-col p-1 [&>button]:justify-start">
        <Button variant="ghost" onClick={() => run(onEdit)}><Pencil className="size-3.5" />{r.editPath}</Button>
        <Button variant="ghost" onClick={() => run(onUnregister)}><Unlink className="size-3.5" />{r.unregister}</Button>
        {onDeleteSource && (
          <Button
            variant="ghost"
            className="text-[var(--danger-text)] hover:text-[var(--danger-text)]"
            onClick={() => run(onDeleteSource)}
          >
            <Trash2 className="size-3.5" />{r.deleteSource}
          </Button>
        )}
      </PopoverContent>
    </Popover>
  );
}
