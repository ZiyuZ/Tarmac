import { Copy, Download, File, Folder, FolderOpen, Trash2 } from 'lucide-react';
import { useI18n } from '../../i18n';
import { resourceExpression, resourceURL, type ResourceEntry, type ResourceLocation } from '../../resources';
import { formatBytes } from '../../utils';
import { Button } from '../ui/button';
import { Hint } from '../ui/tooltip';

interface Props {
  location: ResourceLocation;
  entries: ResourceEntry[];
  sizes: boolean;
  disabled: boolean;
  onEnter: (target: ResourceLocation) => void;
  onCopy: (expression: string) => void;
  onDelete: (target: ResourceLocation, entry: ResourceEntry) => void;
}

export function ResourceList({ location, entries, sizes, disabled, onEnter, onCopy, onDelete }: Props) {
  const { t, lang } = useI18n();
  const projects = location.scope === 'project' && !location.parts.length;
  const formatter = new Intl.DateTimeFormat(lang, { dateStyle: 'short', timeStyle: 'short' });
  if (!entries.length) {
    return (
      <div className="flex flex-col items-center gap-2 px-4 py-12 text-center text-xs text-[var(--text-muted)]">
        <FolderOpen className="size-6" />
        {projects ? t.resources.emptyProjects : t.jobDetail.noFiles}
      </div>
    );
  }
  const columns = projects && sizes ? 'grid-cols-1' : 'grid-cols-[minmax(0,1fr)_auto]';
  const grid = columns + ' items-center gap-x-2 px-3 @min-[550px]:grid-cols-[minmax(0,1fr)_6rem_10rem_6rem] @min-[550px]:px-4';
  return (
    <div className="divide-y divide-[var(--border-hairline)]">
      <div className={`${grid} hidden bg-[var(--bg-subtle)]/60 py-2 text-[11px] font-medium text-[var(--text-muted)] @min-[550px]:grid`}>
        <span>{t.resources.name}</span>
        <span className="text-right">{(!projects || sizes) && t.resources.size}</span>
        <span className="text-right">{t.resources.modified}</span>
      </div>
      {entries.map((entry) => {
        const target = { ...location, parts: [...location.parts, entry.name] };
        const expression = resourceExpression(target);
        const icon = entry.is_dir
          ? <Folder className="size-4 shrink-0 text-[var(--accent)]" />
          : <File className="size-4 shrink-0 text-[var(--text-muted)]" />;
        const label = (
          <span className="flex min-w-0 items-center gap-2 py-1 text-left">
            {icon}
            <span className="min-w-0 [overflow-wrap:anywhere]">{entry.name}</span>
          </span>
        );
        return (
          <div key={entry.name} className={`${grid} grid py-1.5 text-xs hover:bg-[var(--bg-hover)]/50 @min-[550px]:min-h-11`}>
            {entry.is_dir ? (
              <Button variant="ghost" className="h-auto min-w-0 justify-start whitespace-normal px-0 py-0 hover:bg-transparent hover:text-[var(--accent)]"
                disabled={disabled} onClick={() => onEnter(target)}>
                {label}
              </Button>
            ) : label}
            <div className="flex flex-wrap gap-x-2 pl-6 text-[11px] tabular-nums text-[var(--text-muted)] @min-[550px]:contents">
              <span className="text-right empty:hidden @min-[550px]:empty:block">{(!entry.is_dir || sizes) && formatBytes(entry.size)}</span>
              <span className="text-right">{formatter.format(entry.mod_time * 1000)}</span>
            </div>
            {!projects && (
              <div role="group" aria-label={entry.name} className="col-start-2 row-span-2 row-start-1 flex justify-end gap-1 @min-[550px]:col-start-4 @min-[550px]:row-span-1">
                <Hint text={t.resources.copy}>
                  <Button size="icon-sm" variant="ghost" aria-label={t.resources.copy} onClick={() => onCopy(expression)}>
                    <Copy className="size-3.5" />
                  </Button>
                </Hint>
                {!entry.is_dir && (
                  <Hint text={t.jobDetail.download}>
                    <Button size="icon-sm" variant="ghost" asChild>
                      <a href={resourceURL(target, { download: '1' })} download={entry.name} aria-label={t.jobDetail.download}>
                        <Download className="size-3.5" />
                      </a>
                    </Button>
                  </Hint>
                )}
                <Hint text={t.common.delete}>
                  <Button size="icon-sm" variant="ghost" aria-label={t.common.delete}
                    disabled={disabled || !entry.token} onClick={() => onDelete(target, entry)}
                    className="hover:text-[var(--danger-text)]">
                    <Trash2 className="size-3.5" />
                  </Button>
                </Hint>
              </div>
            )}
          </div>
        );
      })}
    </div>
  );
}
