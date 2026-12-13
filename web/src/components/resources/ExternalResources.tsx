import { useEffect, useMemo, useState } from 'react';
import { Copy, Link2, Pencil, Plus, RefreshCw, Search, Unlink, X } from 'lucide-react';
import { api } from '../../api';
import { interpolate, useI18n } from '../../i18n';
import { filterExternal, matchesExternalScope, type ExternalRegistration, type ExternalResource } from '../../resources';
import { Alert } from '../ui/alert';
import { Badge } from '../ui/badge';
import { Button } from '../ui/button';
import { Card } from '../ui/card';
import { ConfirmQuestion } from '../ui/ConfirmQuestion';
import { errMessage, useFeedback } from '../ui/feedback';
import { Input } from '../ui/input';
import { LoadingState } from '../ui/loading-state';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../ui/select';
import { Hint } from '../ui/tooltip';
import { ExternalDialog } from './ExternalDialog';

export function ExternalResources({ node, onCopy }: { node: string; onCopy: (path: string) => void }) {
  const { t } = useI18n();
  const r = t.resources;
  const feedback = useFeedback();
  const [entries, setEntries] = useState<ExternalResource[]>([]);
  const [revision, setRevision] = useState(0);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [filter, setFilter] = useState('all');
  const [search, setSearch] = useState('');
  const [dialog, setDialog] = useState<{ entry?: ExternalResource }>();
  const projects = useMemo(() => [...new Set(entries.map(e => e.project).filter(Boolean))].sort(), [entries]);
  const scope = filter.startsWith('project:') && !projects.includes(filter.slice(8)) ? 'all' : filter;
  const visible = useMemo(() => filterExternal(entries, scope, search), [entries, scope, search]);
  const refresh = () => setRevision(n => n + 1);
  const locked = busy || loading || !!error;

  useEffect(() => {
    let active = true;
    setLoading(true);
    setError('');
    api.listExternal(node).then(result => {
      if (active) setEntries(result.entries ?? []);
    }).catch(err => {
      if (active) setError(errMessage(err));
    }).finally(() => {
      if (active) setLoading(false);
    });
    return () => { active = false; };
  }, [node, revision]);

  async function update(action: () => Promise<unknown>) {
    setBusy(true);
    try {
      await action();
    } catch (err) {
      feedback.error(`${t.common.actionFailed}: ${errMessage(err)}`);
    } finally {
      setBusy(false);
      refresh();
    }
  }

  function save(entry: ExternalRegistration) {
    void update(async () => {
      await api.saveExternal(node, entry);
      setDialog(undefined);
      setSearch('');
      if (!matchesExternalScope(entry.project, scope)) setFilter('all');
    });
  }

  async function unregister(entry: ExternalResource) {
    const confirmed = await feedback.confirm({
      title: <ConfirmQuestion template={r.unregisterQuestion} name={`${entry.project || r.shared}/${entry.name}`} />,
      description: interpolate(r.unregisterHint, { node }),
      confirmLabel: r.unregister,
      destructive: true,
    });
    if (confirmed) void update(() => api.removeExternal(node, entry));
  }

  return (
    <>
      <div className="grid grid-cols-[minmax(0,1fr)_auto_auto] items-center gap-2 @min-[550px]:grid-cols-[minmax(8rem,13rem)_minmax(0,1fr)_auto_auto]">
        <Select value={scope} onValueChange={setFilter}>
          <SelectTrigger className="min-w-0 bg-[var(--bg-surface)]" aria-label={r.scope}><SelectValue /></SelectTrigger>
          <SelectContent className="max-w-[calc(100vw-2rem)]">
            <SelectItem value="all">{r.allScopes}</SelectItem>
            <SelectItem value="shared">{r.shared}</SelectItem>
            <SelectItem value="projects">{r.allProjects}</SelectItem>
            {projects.map(project => (
              <SelectItem key={project} value={'project:' + project}>
                <span className="[overflow-wrap:anywhere]">{project}</span>
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <div className="relative @max-[550px]:order-last @max-[550px]:col-span-full @min-[550px]:max-w-80">
          <Search className="pointer-events-none absolute left-2.5 top-2 size-4 text-[var(--text-muted)]" />
          <Input value={search} onChange={e => setSearch(e.target.value)} aria-label={r.searchExternal}
            placeholder={r.searchExternal} className="bg-[var(--bg-surface)] px-8" />
          {search && (
            <Button size="icon-sm" variant="ghost" className="absolute right-0.5 top-0.5"
              aria-label={t.batches.clearSearch} onClick={() => setSearch('')}>
              <X className="size-3.5" />
            </Button>
          )}
        </div>
        <Hint text={t.app.refresh}>
          <Button size="icon" variant="ghost" disabled={busy || loading} aria-label={t.app.refresh} onClick={refresh}>
            <RefreshCw className={`size-3.5 ${loading ? 'motion-safe:animate-spin' : ''}`} />
          </Button>
        </Hint>
        <Button disabled={locked} onClick={() => setDialog({})}>
          <Plus className="size-3.5" />{r.register}
        </Button>
      </div>
      {error ? <Alert className="[overflow-wrap:anywhere]">{error}</Alert>
        : loading && !entries.length ? <LoadingState /> : (
          <Card className="divide-y divide-[var(--border-hairline)]">
            {!visible.length && (
              <div className="py-10 text-center text-xs text-[var(--text-muted)]">
                {entries.length ? r.noMatches : r.emptyExternal}
              </div>
            )}
            {visible.map(entry => (
              <div key={entry.project + '/' + entry.name} className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2 px-3 py-2 text-xs @min-[550px]:px-4">
                <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
                  <span className="inline-flex min-w-0 items-center gap-1.5 font-medium [overflow-wrap:anywhere]">
                    <Link2 className="size-3.5 shrink-0 text-[var(--text-muted)]" />{entry.name}
                  </span>
                  <Badge variant="muted" className="min-w-0 whitespace-normal py-0 [overflow-wrap:anywhere]">
                    {entry.project || r.shared}
                  </Badge>
                </div>
                <div role="group" aria-label={entry.name} className="flex gap-1 @min-[550px]:row-span-2">
                  <Hint text={r.copyPath}>
                    <Button size="icon-sm" variant="ghost" aria-label={r.copyPath} onClick={() => onCopy(entry.path)}>
                      <Copy className="size-3.5" />
                    </Button>
                  </Hint>
                  <Hint text={r.editPath}>
                    <Button size="icon-sm" variant="ghost" aria-label={r.editPath} disabled={locked}
                      onClick={() => setDialog({ entry })}>
                      <Pencil className="size-3.5" />
                    </Button>
                  </Hint>
                  <Hint text={r.unregister}>
                    <Button size="icon-sm" variant="ghost" aria-label={r.unregister} disabled={locked}
                      className="hover:text-[var(--danger-text)]" onClick={() => unregister(entry)}>
                      <Unlink className="size-3.5" />
                    </Button>
                  </Hint>
                </div>
                <code className="mt-1 whitespace-pre-wrap text-[11px] text-[var(--text-secondary)] [overflow-wrap:anywhere] @max-[550px]:col-span-full @min-[550px]:pl-5">
                  {entry.path}
                </code>
              </div>
            ))}
          </Card>
        )}
      {dialog && <ExternalDialog entry={dialog.entry} entries={entries} scope={scope} saving={busy}
        onClose={() => setDialog(undefined)} onSave={save} />}
    </>
  );
}
