import { useCallback, useEffect, useState } from 'react';
import {
  ChevronDown,
  ChevronRight,
  Download,
  FileText,
  Folder,
  FolderSync,
} from 'lucide-react';
import { api } from '../../api';
import { interpolate, useI18n } from '../../i18n';
import type { Job, WorkerFileEntry } from '../../types';
import { formatBytes } from '../../utils';
import { Button } from '../ui/button';

function triggerDownload(url: string) {
  const link = document.createElement('a');
  link.href = url;
  link.download = '';
  document.body.appendChild(link);
  link.click();
  link.remove();
}

export function FilesPanel({ job }: { job: Job }) {
  const { t } = useI18n();
  const [syncOpen, setSyncOpen] = useState(false);
  const [currentPath, setCurrentPath] = useState('');
  const [fileEntries, setFileEntries] = useState<WorkerFileEntry[]>([]);
  const [filesError, setFilesError] = useState('');

  const loadFiles = useCallback(
    async (path: string) => {
      setFilesError('');
      try {
        const res = await api.listJobFiles(job.id, path);
        setCurrentPath(res.path);
        setFileEntries(res.entries ?? []);
      } catch (err) {
        setFilesError(err instanceof Error ? err.message : 'Unable to list worker files');
        setFileEntries([]);
      }
    },
    [job.id],
  );

  useEffect(() => {
    loadFiles(currentPath);
  }, [currentPath, loadFiles]);

  return (
          <div className="min-h-0 flex-1 space-y-4 overflow-y-auto pr-1">
            {job.sync_summary && (
              <div className="overflow-hidden rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-subtle)]/30">
                {job.sync_summary.skipped_local ? (
                  <div className="flex items-center justify-between gap-2 px-3 py-2 text-xs">
                    <span className="flex items-center gap-2 font-medium text-[var(--text-secondary)]">
                      <FolderSync className="h-3.5 w-3.5 text-[var(--text-muted)]" />
                      {t.jobDetail.syncedCode}
                    </span>
                    <span className="text-[11px] text-[var(--text-muted)]">
                      {t.jobDetail.skippedLocal}
                    </span>
                  </div>
                ) : (
                  (() => {
                    const uploaded = job.sync_summary.uploaded ?? [];
                    const deleted = job.sync_summary.deleted ?? [];
                    const hasChanges = uploaded.length > 0 || deleted.length > 0;
                    return (
                      <div>
                        <button
                          type="button"
                          onClick={() => hasChanges && setSyncOpen((v) => !v)}
                          className={`flex w-full items-center justify-between gap-2 px-3 py-2 text-xs ${
                            hasChanges ? 'cursor-pointer hover:bg-[var(--bg-hover)]/40' : ''
                          }`}
                        >
                          <span className="flex items-center gap-2 font-medium text-[var(--text-secondary)]">
                            {hasChanges ? (
                              syncOpen ? (
                                <ChevronDown className="h-3.5 w-3.5 text-[var(--text-muted)]" />
                              ) : (
                                <ChevronRight className="h-3.5 w-3.5 text-[var(--text-muted)]" />
                              )
                            ) : (
                              <FolderSync className="h-3.5 w-3.5 text-[var(--text-muted)]" />
                            )}
                            {t.jobDetail.syncedCode}
                          </span>
                          <div className="flex items-center gap-1.5 tabular-nums text-[10px] font-medium">
                            {!hasChanges ? (
                              <span className="text-[var(--text-muted)]">
                                {t.jobDetail.noSyncChanges}
                              </span>
                            ) : (
                              <>
                                {uploaded.length > 0 && (
                                  <span className="rounded-full bg-emerald-500/10 px-2 py-0.5 text-[var(--success-text)]">
                                    {interpolate(t.jobDetail.uploadedCount, {
                                      n: uploaded.length,
                                    })}
                                  </span>
                                )}
                                {deleted.length > 0 && (
                                  <span className="rounded-full bg-rose-500/10 px-2 py-0.5 text-[var(--danger-text)]">
                                    {interpolate(t.jobDetail.deletedCount, {
                                      n: deleted.length,
                                    })}
                                  </span>
                                )}
                              </>
                            )}
                          </div>
                        </button>
                        {syncOpen && hasChanges && (
                          <div className="max-h-48 overflow-y-auto border-t border-[var(--border-hairline)] bg-[var(--code-bg)] px-3 py-2 font-mono text-[11px] leading-5">
                            {uploaded.map((file) => (
                              <div
                                key={`up-${file}`}
                                className="truncate text-[var(--success-text)]"
                              >
                                + {file}
                              </div>
                            ))}
                            {deleted.map((file) => (
                              <div
                                key={`del-${file}`}
                                className="truncate text-[var(--danger-text)]"
                              >
                                - {file}
                              </div>
                            ))}
                          </div>
                        )}
                      </div>
                    );
                  })()
                )}
              </div>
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
                      className="flex items-center justify-between px-3 py-2 text-xs"
                    >
                      <span className="flex items-center gap-2 font-mono text-[var(--text-primary)]">
                        <FileText className="h-3.5 w-3.5 text-[var(--text-muted)]" />
                        {art.path}
                      </span>
                      <div className="flex items-center gap-3">
                        <span className="tabular-nums text-[11px] text-[var(--text-muted)]">
                          {formatBytes(art.size_bytes)}
                        </span>
                        <Button
                          variant="ghost"
                          size="sm"
                          onClick={() =>
                            triggerDownload(api.downloadJobFileUrl(job.id, `artifacts/${art.path}`))
                          }
                        >
                          <Download className="h-3 w-3" />
                          {t.jobDetail.download}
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
                  {currentPath && (
                    <span className="ml-2 font-mono font-normal text-[var(--text-muted)]">
                      /{currentPath}
                    </span>
                  )}
                </h3>
                {currentPath && (
                  <Button
                    variant="ghost"
                    size="xs"
                    onClick={() => {
                      const parts = currentPath.split('/').filter(Boolean);
                      parts.pop();
                      setCurrentPath(parts.join('/'));
                    }}
                  >
                    {t.jobDetail.upOneLevel}
                  </Button>
                )}
              </div>

              {filesError ? (
                <div className="rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-subtle)]/50 px-4 py-6 text-center text-xs text-[var(--text-muted)]">
                  {filesError}
                </div>
              ) : fileEntries.length === 0 ? (
                <div className="rounded-lg border border-dashed border-[var(--border-hairline)] px-4 py-6 text-center text-xs text-[var(--text-muted)]">
                  {t.jobDetail.noFiles}
                </div>
              ) : (
                <div className="divide-y divide-[var(--border-hairline)] rounded-lg border border-[var(--border-hairline)]">
                  {fileEntries.map((entry) => (
                    <div
                      key={entry.path}
                      className="flex items-center justify-between px-3 py-2 text-xs hover:bg-[var(--bg-hover)]/50"
                    >
                      {entry.is_dir ? (
                        <button
                          type="button"
                          onClick={() => setCurrentPath(entry.path)}
                          className="flex items-center gap-2 font-mono font-medium text-[var(--text-primary)] hover:text-[var(--text-secondary)] cursor-pointer"
                        >
                          <Folder className="h-3.5 w-3.5 text-[var(--text-muted)]" />
                          {entry.name}/
                        </button>
                      ) : (
                        <span className="flex items-center gap-2 font-mono text-[var(--text-primary)]">
                          <FileText className="h-3.5 w-3.5 text-[var(--text-muted)]" />
                          {entry.name}
                        </span>
                      )}
                      <div className="flex items-center gap-3">
                        {!entry.is_dir && (
                          <>
                            <span className="tabular-nums text-[11px] text-[var(--text-muted)]">
                              {formatBytes(entry.size_bytes)}
                            </span>
                            <Button
                              variant="ghost"
                              size="sm"
                              onClick={() =>
                                triggerDownload(api.downloadJobFileUrl(job.id, entry.path))
                              }
                            >
                              <Download className="h-3 w-3" />
                              {t.jobDetail.download}
                            </Button>
                          </>
                        )}
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </div>
          </div>
  );
}
