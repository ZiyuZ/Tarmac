import { useEffect, useRef, useState } from 'react';
import { Eye, EyeOff } from 'lucide-react';
import { api } from '../../api';
import { interpolate, useI18n } from '../../i18n';
import type { Job, JobRevision } from '../../types';
import { formatTimestamp } from '../../utils';
import { Alert } from '../ui/alert';
import { Button } from '../ui/button';
import { Dialog, DialogBody, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '../ui/dialog';
import { errMessage } from '../ui/feedback';
import { LoadingState } from '../ui/loading-state';
import { CommandBlock } from './CommandBlock';

export function JobHistoryDialog({ job, selectedRevision, onClose }: {
  job: Job; selectedRevision?: number; onClose: () => void;
}) {
  const { t } = useI18n();
  const c = t.jobConfig;
  const [rows, setRows] = useState<JobRevision[]>();
  const [error, setError] = useState('');
  const selected = useRef<HTMLElement>(null);

  useEffect(() => {
    setError('');
    const controller = new AbortController();
    const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(30000)]);
    api.listJobRevisions(job.id, signal).then(result => {
      if (!controller.signal.aborted) setRows(result);
    }).catch(err => {
      if (!controller.signal.aborted) setError(errMessage(err));
    });
    return () => controller.abort();
  }, [job.id, job.config_revision, job.attempt, job.execution_id]);

  useEffect(() => {
    if (selectedRevision) selected.current?.scrollIntoView({ block: 'nearest' });
  }, [rows, selectedRevision]);

  return (
    <Dialog open onOpenChange={open => { if (!open) onClose(); }}>
      <DialogContent className="max-w-2xl">
        <DialogHeader>
          <DialogTitle>{c.history}</DialogTitle>
          <DialogDescription>{job.name}</DialogDescription>
        </DialogHeader>
        <DialogBody className="space-y-3 text-xs">
          {error ? <Alert>{error}</Alert> : !rows ? <LoadingState /> : !rows.length ? <p>{c.noHistory}</p>
            : rows.map(({ revision, created_at, config, attempts }) => {
              const active = revision === (selectedRevision ?? job.config_revision);
              return (
                <section key={revision} aria-current={active || undefined} ref={active ? selected : undefined}
                  className={`space-y-2 rounded-xl border p-3 ${active ? 'border-[var(--accent)]/60' : 'border-[var(--border-hairline)]'}`}>
                  <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
                    <h3 className="font-medium">{interpolate(c.revision, { n: revision })}</h3>
                    <span className="text-[var(--text-secondary)]">{attempts?.length
                      ? attempts.map(n => interpolate(t.logViewer.attempt, { n })).join(' · ')
                      : c.unused}</span>
                    <span className="text-[11px] text-[var(--text-muted)] sm:ml-auto">{formatTimestamp(created_at)}</span>
                  </div>
                  <CommandBlock command={config.command} />
                  <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1 text-[11px] text-[var(--text-secondary)] [&>dd]:text-right [&>dd]:[overflow-wrap:anywhere]">
                    <dt>{t.newJob.workDir}</dt><dd className="font-mono">{config.work_dir || c.noWorkDir}</dd>
                    {!!config.depends_on?.length && <><dt>{c.dependencies}</dt><dd>{config.depends_on.join(', ')}</dd></>}
                    {!!config.collect_glob && <><dt>{t.newJob.collectGlob}</dt><dd className="font-mono">{config.collect_glob}</dd></>}
                    <dt>{t.newJob.targetNode}</dt><dd>{config.node || 'auto'}</dd>
                    {!!config.require_tags?.length && <><dt>{c.tags}</dt><dd>{config.require_tags.join(', ')}</dd></>}
                    <dt>{t.newJob.gpus}</dt><dd>{config.gpus}</dd>
                    <dt>{t.newJob.maxRetries}</dt><dd>{config.max_retries}</dd>
                    {!!config.min_vram_mb && <><dt>{t.newJob.minVram}</dt><dd>{config.min_vram_mb}</dd></>}
                    {!!config.min_disk_gb && <><dt>{t.jobActions.minDisk}</dt><dd>{config.min_disk_gb}</dd></>}
                  </dl>
                  {(config.clean_workspace || config.inject_python) && (
                    <ul className="flex flex-wrap gap-x-4 gap-y-1 text-[11px] text-[var(--text-secondary)]">
                      {config.clean_workspace && <li>{t.newJob.cleanWorkspace}</li>}
                      {config.inject_python && <li>{t.newJob.injectPython}</li>}
                    </ul>
                  )}
                  {Object.keys(config.env ?? {}).length > 0 && <Environment env={config.env} />}
                </section>
              );
            })}
        </DialogBody>
      </DialogContent>
    </Dialog>
  );
}

function Environment({ env }: { env: Record<string, string> }) {
  const { t } = useI18n();
  const [visible, setVisible] = useState<string>();
  return (
    <div className="border-t border-[var(--border-hairline)] pt-2 text-[11px]">
      <p className="font-medium text-[var(--text-secondary)]">{t.nodes.envVars}</p>
      {Object.entries(env).map(([name, value]) => (
        <div key={name} className="flex items-center gap-2">
          <code className="min-w-0 flex-1 whitespace-pre-wrap [overflow-wrap:anywhere]">
            {name} = {visible === name ? value : '••••••'}
          </code>
          <Button variant="ghost" size="icon-sm" aria-label={`${visible === name ? t.jobConfig.hide : t.jobConfig.show} ${name}`}
            onClick={() => setVisible(visible === name ? undefined : name)}>
            {visible === name ? <EyeOff className="size-3.5" /> : <Eye className="size-3.5" />}
          </Button>
        </div>
      ))}
    </div>
  );
}
