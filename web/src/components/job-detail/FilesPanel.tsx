import { useEffect, useState } from 'react';
import {
  ChevronDown,
  ChevronRight,
  Download,
  FileText,
  Folder,
  FolderSync,
  LoaderCircle,
  RefreshCw,
} from 'lucide-react';
import { api } from '../../api';
import { interpolate, useI18n } from '../../i18n';
import type { Job, SyncSummary, WorkerFileEntry } from '../../types';
import { formatBytes } from '../../utils';
import { Button } from '../ui/button';
import { StorageReadout } from '../resources/StorageReadout';
import { LoadingState } from '../ui/loading-state';
import { Hint } from '../ui/tooltip';

const INTERNAL_OUTPUT_FILES = new Set(['output.log', 'metrics.jsonl', 'exit.json']);

function triggerDownload(url: string) {
  const link = document.createElement('a');
  link.href = url;
  link.download = '';
  document.body.appendChild(link);
  link.click();
  link.remove();
}

interface FilesPanelProps {
  job: Job;
  currentPath: string;
  setCurrentPath: (path: string) => void;
  syncOpen: boolean;
  onToggleSync: () => void;
}

export function FilesPanel({
  job,
  currentPath,
  setCurrentPath,
  syncOpen,
  onToggleSync,
}: FilesPanelProps) {
  const { t } = useI18n();
  const [listing, setListing] = useState<{ path: string; entries: WorkerFileEntry[] }>();
  const fileEntries = listing?.entries;
  const shownPath = listing?.path ?? currentPath;
  const [revision, retry] = useState(0);
  const [filesError, setFilesError] = useState('');

  useEffect(() => {
    let active = true;
    setFilesError('');
    api
      .listJobFiles(job.id, currentPath)
      .then((res) => {
        if (active) setListing({ path: currentPath, entries: res.entries ?? [] });
      })
      .catch((err) => {
        if (active)
          setFilesError(err instanceof Error ? err.message : 'Unable to list worker files');
      });
    return () => {
      active = false;
    };
  }, [currentPath, job.id, revision]);

  return (
    <div className="min-h-0 flex-1 space-y-4 overflow-y-auto [overflow-wrap:anywhere]">
      <StorageReadout scope="job" id={job.id} />
      {job.sync_summary?.mode && (
        <SyncDetails sync={job.sync_summary} open={syncOpen} onToggle={onToggleSync} />
      )}

      {job.artifacts && job.artifacts.length > 0 && (
        <div>
          <h3 className="mb-2 text-xs font-semibold text-[var(--text-secondary)]">
            {t.jobDetail.collectedArtifacts}
          </h3>
          <div className="divide-y divide-[var(--border-hairline)] rounded-lg border border-[var(--border-hairline)]">
            {job.artifacts.map((art) => (
              <div
                key={art.path}
                className="flex items-center justify-between gap-2 px-3 py-2 text-xs"
              >
                <span className="flex items-center gap-2 font-mono text-[var(--text-primary)]">
                  <FileText className="h-3.5 w-3.5 shrink-0 text-[var(--text-muted)]" />
                  {art.path}
                </span>
                <div className="flex shrink-0 items-center gap-2">
                  <span className="tabular-nums text-[11px] text-[var(--text-muted)]">
                    {formatBytes(art.size_bytes)}
                  </span>
                  <Button
                    variant="ghost"
                    size="sm"
                    aria-label={t.jobDetail.download}
                    className="@max-[420px]:w-7 @max-[420px]:px-0"
                    onClick={() =>
                      triggerDownload(api.downloadJobFileUrl(job.id, `artifacts/${art.path}`))
                    }
                  >
                    <Download className="h-3 w-3" />
                    <span className="@max-[420px]:hidden">{t.jobDetail.download}</span>
                  </Button>
                </div>
              </div>
            ))}
          </div>
        </div>
      )}

      <div>
        <div className="mb-2 flex items-center justify-between">
          <h3 className="text-xs font-semibold text-[var(--text-secondary)]">
            {t.jobDetail.remoteOutputDir}
            {shownPath && (
              <span className="ml-2 font-mono font-normal text-[var(--text-muted)]">
                /{shownPath}
              </span>
            )}
          </h3>
          <div className="flex items-center gap-1">
            {listing && shownPath !== currentPath && !filesError && (
              <LoaderCircle
                className="size-4 motion-safe:animate-spin"
                aria-label={t.app.loading}
                role="status"
              />
            )}
            {shownPath && (
              <Button
                variant="ghost"
                size="xs"
                onClick={() => {
                  const parts = shownPath.split('/').filter(Boolean);
                  parts.pop();
                  setCurrentPath(parts.join('/'));
                }}
              >
                {t.jobDetail.upOneLevel}
              </Button>
            )}
            <Hint text={t.app.refresh}>
              <Button
                variant="ghost"
                size="icon-sm"
                aria-label={t.app.refresh}
                onClick={() => retry((n) => n + 1)}
              >
                <RefreshCw className="size-3.5" />
              </Button>
            </Hint>
          </div>
        </div>

        {filesError && (
          <div className="rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-subtle)]/50 px-4 py-6 text-center text-xs text-[var(--text-muted)]">
            {filesError}
            <Button variant="outline" size="xs" className="ml-2" onClick={() => retry((n) => n + 1)}>
              {t.app.refresh}
            </Button>
          </div>
        )}
        {!fileEntries ? (
          !filesError && <LoadingState />
        ) : fileEntries.length === 0 ? (
          <div className="rounded-lg border border-dashed border-[var(--border-hairline)] px-4 py-6 text-center text-xs text-[var(--text-muted)]">
            {t.jobDetail.noFiles}
          </div>
        ) : (() => {
          const isRoot = !shownPath;
          const primaryEntries = isRoot
            ? fileEntries.filter((e) => e.is_dir || !INTERNAL_OUTPUT_FILES.has(e.name))
            : fileEntries;
          const internalEntries = isRoot
            ? fileEntries.filter((e) => !e.is_dir && INTERNAL_OUTPUT_FILES.has(e.name))
            : [];
          const renderRow = (entry: WorkerFileEntry) => (
            <div
              key={entry.path}
              className="flex items-center justify-between gap-2 px-3 py-2 text-xs hover:bg-[var(--bg-hover)]/50"
            >
              {entry.is_dir ? (
                <button
                  type="button"
                  onClick={() => setCurrentPath(entry.path)}
                  className="flex items-center gap-2 font-mono font-medium text-[var(--text-primary)] hover:text-[var(--text-secondary)] cursor-pointer"
                >
                  <Folder className="h-3.5 w-3.5 shrink-0 text-[var(--accent)]" />
                  {entry.name}/
                </button>
              ) : (
                <span className="flex items-center gap-2 font-mono text-[var(--text-primary)]">
                  <FileText className="h-3.5 w-3.5 shrink-0 text-[var(--text-muted)]" />
                  {entry.name}
                </span>
              )}
              <div className="flex shrink-0 items-center gap-2">
                {!entry.is_dir && (
                  <>
                    <span className="tabular-nums text-[11px] text-[var(--text-muted)]">
                      {formatBytes(entry.size_bytes)}
                    </span>
                    <Button
                      variant="ghost"
                      size="sm"
                      aria-label={t.jobDetail.download}
                      className="@max-[420px]:w-7 @max-[420px]:px-0"
                      onClick={() => triggerDownload(api.downloadJobFileUrl(job.id, entry.path))}
                    >
                      <Download className="h-3 w-3" />
                      <span className="@max-[420px]:hidden">{t.jobDetail.download}</span>
                    </Button>
                  </>
                )}
              </div>
            </div>
          );
          return (
            <div className="space-y-3">
              {primaryEntries.length > 0 && (
                <div className="divide-y divide-[var(--border-hairline)] rounded-lg border border-[var(--border-hairline)]">
                  {primaryEntries.map(renderRow)}
                </div>
              )}
              {internalEntries.length > 0 && (
                <details open={primaryEntries.length === 0} className="rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-subtle)]/30">
                  <summary className="cursor-pointer select-none px-3 py-2 text-[11px] font-medium text-[var(--text-muted)] hover:text-[var(--text-secondary)]">
                    {t.jobDetail.internalFiles} ({internalEntries.length})
                  </summary>
                  <div className="divide-y divide-[var(--border-hairline)] border-t border-[var(--border-hairline)]">
                    {internalEntries.map(renderRow)}
                  </div>
                </details>
              )}
            </div>
          );
        })()}
      </div>
    </div>
  );
}

function SyncDetails({ sync, open, onToggle }: {
  sync: SyncSummary;
  open: boolean;
  onToggle: () => void;
}) {
  const { t } = useI18n();
  const { mode, source_dir, target_dir, uploaded = [], deleted = [] } = sync;
  const hasChanges = uploaded.length > 0 || deleted.length > 0;
  const expandable = !!source_dir || !!target_dir || hasChanges;
  const Icon = expandable ? (open ? ChevronDown : ChevronRight) : FolderSync;
  const status = mode === 'local' ? t.jobDetail.sharedLocal
    : mode === 'no_work_dir' ? t.jobDetail.noWorkDir
    : !hasChanges ? t.jobDetail.noSyncChanges : undefined;

  return (
    <div className="overflow-hidden rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-subtle)]/30">
      <button
        type="button"
        disabled={!expandable}
        aria-expanded={expandable ? open : undefined}
        onClick={onToggle}
        className="flex w-full items-center justify-between gap-2 px-3 py-2 text-xs enabled:cursor-pointer enabled:hover:bg-[var(--bg-hover)]/40"
      >
        <span className="flex shrink-0 items-center gap-2 font-medium text-[var(--text-secondary)]">
          <Icon className="size-3.5 text-[var(--text-muted)]" />
          {t.jobDetail.syncedCode}
        </span>
        {status ? (
          <span className="text-right text-[11px] text-[var(--text-muted)]">{status}</span>
        ) : (
          <span className="flex flex-wrap justify-end gap-1.5 text-[10px] font-medium tabular-nums">
            {uploaded.length > 0 && (
              <span className="rounded-full bg-[var(--success-soft)] px-2 py-0.5 text-[var(--success-text)]">
                {interpolate(t.jobDetail.uploadedCount, { n: uploaded.length })}
              </span>
            )}
            {deleted.length > 0 && (
              <span className="rounded-full bg-[var(--danger-soft)] px-2 py-0.5 text-[var(--danger-text)]">
                {interpolate(t.jobDetail.deletedCount, { n: deleted.length })}
              </span>
            )}
          </span>
        )}
      </button>
      {open && expandable && (
        <div className="max-h-48 overflow-y-auto border-t border-[var(--border-hairline)] bg-[var(--code-bg)] px-3 py-2 font-mono text-[11px] leading-5">
          {(source_dir || target_dir) && (
            <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 text-[var(--text-secondary)] [&>dt]:font-sans">
              {source_dir && <><dt>{t.newJob.workDir}</dt><dd>{source_dir}</dd></>}
              {target_dir && target_dir !== source_dir && <><dt>{t.jobDetail.workspace}</dt><dd>{target_dir}</dd></>}
            </dl>
          )}
          {uploaded.map(file => <div key={file} className="text-[var(--success-text)]">+ {file}</div>)}
          {deleted.map(file => <div key={file} className="text-[var(--danger-text)]">- {file}</div>)}
        </div>
      )}
    </div>
  );
}
