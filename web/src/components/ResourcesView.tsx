import { useEffect, useRef, useState } from 'react';
import { ArrowLeft, ChevronRight, Copy, FolderPlus, LoaderCircle, RefreshCw, Server, Upload } from 'lucide-react';
import { api } from '../api';
import { interpolate, useI18n } from '../i18n';
import { resourceExpression, type ResourceEntry, type ResourceLocation } from '../resources';
import type { Node } from '../types';
import { ExternalResources } from './resources/ExternalResources';
import { FolderSizes } from './resources/FolderSizes';
import { FolderDialog } from './resources/FolderDialog';
import { ResourceList } from './resources/ResourceList';
import { Alert } from './ui/alert';
import { Button } from './ui/button';
import { Card } from './ui/card';
import { ConfirmQuestion } from './ui/ConfirmQuestion';
import { Dialog, DialogBody, DialogContent, DialogDescription, DialogHeader, DialogTitle } from './ui/dialog';
import { errMessage, useFeedback } from './ui/feedback';
import { LoadingState } from './ui/loading-state';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from './ui/select';
import { Tabs, TabsList, TabsTrigger } from './ui/tabs';
import { Hint } from './ui/tooltip';

export function ResourcesView({ nodes }: { nodes: Node[] }) {
  const { t } = useI18n();
  const online = nodes.filter(node => node.status === 'online');
  const preferred = online.find(node => node.is_default) ?? online[0] ?? nodes[0];
  const [external, setExternal] = useState(false);
  const [selected, select] = useState(preferred?.id);
  const node = nodes.find(node => node.id === selected) ?? preferred;
  if (!node) {
    return <Card className="p-8 text-center text-xs text-[var(--text-muted)]">{t.app.noNodesConfigured}</Card>;
  }
  return <ResourceBrowser key={JSON.stringify([node.id, node.resource_root])} node={node} nodes={nodes}
    select={select} external={external} setExternal={setExternal} />;
}

function ResourceBrowser({ node, nodes, select, external, setExternal }: {
  node: Node;
  nodes: Node[];
  select: (id: string) => void;
  external: boolean;
  setExternal: (external: boolean) => void;
}) {
  const { t } = useI18n();
  const r = t.resources;
  const feedback = useFeedback();
  const [location, navigate] = useState<ResourceLocation>({ node: node.id, scope: 'project', parts: [] });
  const { scope, parts } = location;
  const projects = scope === 'project' && !parts.length;
  const [revision, setRevision] = useState(0);
  const refresh = () => setRevision(n => n + 1);
  const [listing, setListing] = useState<{
    location: ResourceLocation;
    revision: number;
    entries?: ResourceEntry[];
    sizes?: boolean;
    error?: string;
  }>();
  const current = listing?.location === location ? listing : undefined;
  const online = !external && node.status === 'online';
  const loading = online && current?.revision !== revision;
  const [busy, setBusy] = useState('');
  const [create, setCreate] = useState(false);
  const [manualCopy, setManualCopy] = useState('');
  const fileInput = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!online) {
      setListing(undefined);
      setCreate(false);
      return;
    }
    const controller = new AbortController();
    const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(30000)]);
    api.listResources(location, signal).then(({ entries }) => {
      if (!controller.signal.aborted) setListing({ location, revision, entries: entries ?? [] });
    }).catch(error => {
      if (!controller.signal.aborted) setListing({ location, revision, error: errMessage(error) });
    });
    return () => controller.abort();
  }, [online, location, revision]);

  async function copy(expression: string) {
    try {
      await navigator.clipboard.writeText(expression);
      feedback.success(t.jobDetail.copied);
    } catch {
      setManualCopy(expression);
    }
  }

  async function mutate(operation: () => Promise<void>, message = t.app.loading) {
    setBusy(message);
    try {
      await operation();
    } catch (error) {
      feedback.error(`${t.common.actionFailed}: ${errMessage(error)}`);
    } finally {
      setBusy('');
      refresh();
    }
  }

  function makeFolder(name: string, exists: boolean) {
    setCreate(false);
    const target = { ...location, parts: [...parts, name] };
    if (exists) return navigate(target);
    void mutate(async () => {
      await api.createResourceFolder(target);
      if (projects) navigate(target);
    });
  }

  function upload(file: File) {
    const name = file.name;
    if (current?.entries?.some(entry => entry.name === name)) {
      feedback.error(interpolate(r.exists, { name }));
      return;
    }
    void mutate(async () => {
      await api.uploadResource({ ...location, parts: [...parts, name] }, file);
      feedback.success(interpolate(r.uploaded, { name }));
    }, interpolate(r.uploading, { name }));
  }

  async function remove(target: ResourceLocation, entry: ResourceEntry) {
    const token = entry.token;
    if (!token) return;
    const confirmed = await feedback.confirm({
      title: <ConfirmQuestion template={r.delete} name={[target.scope === 'project' ? r.projects : r.shared, ...target.parts].join('/')} />,
      description: interpolate(entry.is_dir ? r.deleteFolder : r.deleteFile, { node: node.id }),
      confirmLabel: t.common.delete,
      destructive: true,
    });
    if (confirmed) void mutate(async () => { await api.deleteResource(target, token); });
  }

  const locked = !!busy || loading || !current?.entries;
  const root = scope === 'project' ? r.projects : r.shared;
  const goUp = (count: number) => navigate({ ...location, parts: parts.slice(0, count) });
  return (
    <div className="@container h-full space-y-3 overflow-y-auto">
      <div className="flex flex-wrap items-center gap-2">
        <Select value={node.id} onValueChange={select} disabled={!!busy}>
          <SelectTrigger aria-label={r.node} className="min-w-0 flex-1 bg-[var(--bg-surface)] @max-[420px]:basis-full @min-[500px]:max-w-52">
            <SelectValue />
          </SelectTrigger>
          <SelectContent className="max-w-[calc(100vw-2rem)]">
            {nodes.map(n => (
              <SelectItem key={n.id} value={n.id}>
                <span className="inline-flex max-w-full items-center gap-1.5 align-middle">
                  <Server className="size-3.5 shrink-0 text-[var(--text-muted)]" />
                  <span className="truncate">{n.id}</span>
                  {n.status !== 'online' && <span className="text-[var(--text-muted)]">{t.status[n.status]}</span>}
                </span>
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Tabs className="@max-[420px]:w-full" value={external ? 'external' : scope} onValueChange={value => {
          setExternal(value === 'external');
          if (value === 'project' || value === 'shared') navigate({ ...location, scope: value, parts: [] });
        }}>
          <TabsList className="@max-[420px]:w-full @max-[420px]:[&>button]:flex-1">
            <TabsTrigger value="project" disabled={!!busy} className="px-2.5">{r.projects}</TabsTrigger>
            <TabsTrigger value="shared" disabled={!!busy} className="px-2.5">{r.shared}</TabsTrigger>
            <TabsTrigger value="external" disabled={!!busy} className="px-2.5">{r.external}</TabsTrigger>
          </TabsList>
        </Tabs>
        {online && (
          <div className="ml-auto flex items-center justify-end gap-2 @max-[790px]:w-full">
            <div className="flex @max-[790px]:mr-auto">
              <Hint text={t.app.refresh}>
                <Button variant="ghost" size="icon" aria-label={t.app.refresh} disabled={loading || !!busy} onClick={refresh}>
                  <RefreshCw className={`size-3.5 ${loading ? 'motion-safe:animate-spin' : ''}`} />
                </Button>
              </Hint>
              {!locked && current?.entries?.some(entry => entry.is_dir) && (
                <FolderSizes location={location}
                  onLoad={entries => setListing({ location, revision, entries, sizes: true })} />
              )}
            </div>
            <Button variant={projects ? 'default' : 'outline'} disabled={locked} className="@max-[350px]:px-2"
              onClick={() => setCreate(true)}>
              <FolderPlus className="size-3.5" />
              {projects ? r.newProject : r.newFolder}
            </Button>
            {!projects && (
              <>
                <input type="file" hidden ref={fileInput} onChange={e => {
                  const file = e.target.files?.[0];
                  e.target.value = '';
                  if (file) upload(file);
                }} />
                <Button disabled={locked} className="@max-[350px]:px-2" onClick={() => fileInput.current?.click()}>
                  <Upload className="size-3.5" />{r.upload}
                </Button>
              </>
            )}
          </div>
        )}
      </div>
      {external ? (
        <ExternalResources node={node.id} onCopy={copy} />
      ) : !online ? (
        <Card className="p-8 text-center text-xs text-[var(--text-muted)]">{r.offline}</Card>
      ) : (
        <>
          {!projects && (
            <nav aria-label={r.path} className="flex items-center gap-1 text-xs text-[var(--text-secondary)]">
              {parts.length > 0 && (
                <Hint text={t.jobDetail.upOneLevel}>
                  <Button variant="ghost" size="icon-sm" className="shrink-0" disabled={!!busy}
                    aria-label={t.jobDetail.upOneLevel} onClick={() => goUp(parts.length - 1)}>
                    <ArrowLeft className="size-3.5" />
                  </Button>
                </Hint>
              )}
              <div className="flex min-w-0 flex-wrap items-center">
                {[root, ...parts].map((part, i) => (
                  <span key={i} className="inline-flex min-w-0 max-w-full items-center gap-1">
                    {i > 0 && <ChevronRight className="size-3 shrink-0 text-[var(--text-muted)]" />}
                    {i === parts.length ? (
                      <span aria-current="location" className="px-1 font-semibold [overflow-wrap:anywhere]">
                        {!parts.length ? <code className="font-mono font-medium">$TARMAC_RESOURCES_DIR</code> : part}
                      </span>
                    ) : (
                      <Button variant="ghost" size="xs" className="min-w-0 px-1" disabled={!!busy} onClick={() => goUp(i)}>
                        <span className="max-w-36 truncate">{part}</span>
                      </Button>
                    )}
                  </span>
                ))}
              </div>
              <Hint text={r.copy}>
                <Button variant="ghost" size="icon-sm" className="shrink-0" aria-label={r.copy}
                  onClick={() => copy(resourceExpression(location))}>
                  <Copy className="size-3.5" />
                </Button>
              </Hint>
            </nav>
          )}
          {busy && (
            <div role="status" className="flex items-center gap-2 text-xs text-[var(--text-secondary)]">
              <LoaderCircle className="size-4 shrink-0 motion-safe:animate-spin" />
              <span className="truncate">{busy}</span>
            </div>
          )}
          {current?.error ? (
            <Alert className="[overflow-wrap:anywhere]">{current.error}</Alert>
          ) : current?.entries ? (
            <Card className="overflow-hidden">
              <ResourceList location={location} entries={current.entries} sizes={!!current.sizes} disabled={locked}
                onEnter={navigate} onCopy={copy} onDelete={remove} />
            </Card>
          ) : <LoadingState />}
          {scope === 'shared' && !parts.length && <p className="text-xs text-[var(--text-muted)]">{r.sharedHint}</p>}
        </>
      )}
      {create && current?.entries && <FolderDialog projects={projects} entries={current.entries}
        onClose={() => setCreate(false)} onSubmit={makeFolder} />}
      <Dialog open={!!manualCopy} onOpenChange={open => { if (!open) setManualCopy(''); }}>
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>{external ? r.copyPath : r.copy}</DialogTitle>
            <DialogDescription>{r.manualCopy}</DialogDescription>
          </DialogHeader>
          <DialogBody>
            <code tabIndex={0} className="block select-all rounded bg-[var(--code-bg)] p-2 text-xs [overflow-wrap:anywhere]">
              {manualCopy}
            </code>
          </DialogBody>
        </DialogContent>
      </Dialog>
    </div>
  );
}
