import { useState } from 'react';
import { Copy, Download, Ellipsis, File, Folder, FolderOpen, Link2, Pencil, Trash2, Unlink } from 'lucide-react';
import { useI18n } from '../../i18n';
import { resourceExpression, resourceURL, type ExternalResource, type ResourceEntry, type ResourceLocation, type ResourceRow } from '../../resources';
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
  disabled: boolean;
  refsDisabled: boolean;
  onEnter: (target: ResourceLocation) => void;
  onCopy: (expression: string) => void;
  onDelete: (target: ResourceLocation, entry: ResourceEntry) => void;
}

export function ResourceList({ location, rows, filtered, sizes, disabled, refsDisabled, onEnter, onCopy, onDelete, ...actions }: Props) {
  const { t, lang } = useI18n();
  const r = t.resources;
  const projects = location.scope === 'project' && !location.parts.length;
  const formatter = new Intl.DateTimeFormat(lang, { dateStyle: 'short', timeStyle: 'short' });
  if (!rows.length) {
    return (
      <div className="flex flex-col items-center gap-2 px-4 py-12 text-center text-xs text-[var(--text-muted)]">
        <FolderOpen className="size-6" />
        {filtered ? r.noMatches : projects ? r.emptyProjects : t.jobDetail.noFiles}
      </div>
    );
  }
  const columns = projects ? 'grid-cols-1' : 'grid-cols-[minmax(0,1fr)_auto]';
  const grid = columns + ' items-center gap-x-2 px-3 @min-[550px]:grid-cols-[minmax(0,1fr)_6rem_10rem_6rem] @min-[550px]:px-4';
  return (
    <div className="divide-y divide-[var(--border-hairline)]">
      <div className={`${grid} hidden bg-[var(--bg-subtle)]/60 py-2 text-[11px] font-medium text-[var(--text-muted)] @min-[550px]:grid`}>
        <span>{r.name}</span>
        <span className="text-right">{(!projects || sizes) && r.size}</span>
        <span className="text-right">{r.modified}</span>
      </div>
      {rows.map(({ name, managed, reference }) => {
        const folder = projects || managed?.is_dir;
        const target = { ...location, parts: [...location.parts, name] };
        const copy = reference ? r.copyPath : r.copy;
        const Icon = reference ? Link2 : folder ? Folder : File;
        const label = (
          <span className="flex min-w-0 items-center gap-2 py-1 text-left">
            <Icon className={`size-4 shrink-0 ${folder ? 'text-[var(--accent)]' : 'text-[var(--text-muted)]'}`} />
            <span className="min-w-0 [overflow-wrap:anywhere]">{name}</span>
            {reference && <span className="shrink-0 rounded bg-[var(--bg-subtle)] px-1.5 py-0.5 text-[10px] text-[var(--text-muted)]">{r.reference}</span>}
          </span>
        );
        return (
          <div key={(reference ? 'ref:' : 'file:') + name} className={`${grid} grid py-1.5 text-xs hover:bg-[var(--bg-hover)]/50 @min-[550px]:min-h-11`}>
            {folder ? (
              <Button variant="ghost" className="h-auto min-w-0 justify-start whitespace-normal px-0 py-0 hover:bg-transparent hover:text-[var(--accent)]"
                disabled={projects ? disabled && refsDisabled : disabled} onClick={() => onEnter(target)}>
                {label}
              </Button>
            ) : label}
            {reference ? (
              <>
                <code dir="ltr" className="col-span-full row-start-2 whitespace-pre-wrap pl-6 text-[11px] text-[var(--text-secondary)] [overflow-wrap:anywhere] @min-[550px]:col-span-1">
                  {reference.path}
                </code>
                <span className="hidden text-right text-[var(--text-muted)] @min-[550px]:block">—</span>
                <span className="hidden text-right text-[var(--text-muted)] @min-[550px]:block">—</span>
              </>
            ) : managed && (
              <div className="col-start-1 row-start-2 flex flex-wrap gap-x-2 pl-6 text-[11px] tabular-nums text-[var(--text-muted)] @min-[550px]:contents">
                <span className="text-right empty:hidden @min-[550px]:empty:block">{(!folder || sizes) && formatBytes(managed.size)}</span>
                <span className="text-right">{formatter.format(managed.mod_time * 1000)}</span>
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
                    <Button size="icon-sm" variant="ghost" aria-label={t.common.delete}
                      disabled={disabled || !managed.token} onClick={() => onDelete(target, managed)}
                      className="hover:text-[var(--danger-text)]">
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
          <Button variant="ghost" className="text-[var(--danger-text)] hover:text-[var(--danger-text)]"
            onClick={() => run(onDeleteSource)}>
            <Trash2 className="size-3.5" />{r.deleteSource}
          </Button>
        )}
      </PopoverContent>
    </Popover>
  );
}
