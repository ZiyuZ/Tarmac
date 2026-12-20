import { useMemo, useRef, useState } from 'react';
import { ArrowLeft, ChevronRight, Copy, FolderPlus, HardDrive, Link2, LoaderCircle, RefreshCw, Search, Server, Upload, X } from 'lucide-react';
import { api } from '../api';
import { interpolate, useI18n } from '../i18n';
import { filterResourceRows, resourceExpression, resourceRows, type ExternalRegistration, type ExternalResource, type ResourceEntry, type ResourceLocation } from '../resources';
import type { Node } from '../types';
import { ExternalDialog } from './resources/ExternalDialog';
import { FolderDialog } from './resources/FolderDialog';
import { FolderSizes } from './resources/FolderSizes';
import { ResourceList } from './resources/ResourceList';
import { StorageOverview } from './resources/StorageOverview';
import { useDirectory } from './resources/useDirectory';
import { useNodeStorage } from './resources/useNodeStorage';
import { useReferenceActions } from './resources/useReferenceActions';
import { Alert } from './ui/alert';
import { Button } from './ui/button';
import { Card } from './ui/card';
import { ConfirmQuestion } from './ui/ConfirmQuestion';
import { errMessage, useFeedback } from './ui/feedback';
import { InfoTip } from './ui/InfoTip';
import { Input } from './ui/input';
import { LoadingState } from './ui/loading-state';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from './ui/select';
import { Tabs, TabsList, TabsTrigger } from './ui/tabs';
import { Hint } from './ui/tooltip';

const CONTROLLER_TARGET = '__controller__';

export function ResourcesView({ nodes, onOpenJob }: { nodes: Node[]; onOpenJob?: (jobId: string) => void }) {
  const online = nodes.filter((node) => node.status === 'online');
  const preferred = online.find((node) => node.is_default) ?? online[0] ?? nodes[0];
  const [selected, select] = useState(preferred?.id);
  const node = nodes.find((item) => item.id === selected) ?? preferred;
  return (
    <div className="@container h-full space-y-3 overflow-y-auto">
      {node ? (
        <ResourceBrowser key={JSON.stringify([node.id, node.resource_root])} node={node} nodes={nodes} select={select} onOpenJob={onOpenJob} />
      ) : (
        <ControllerOnlyStorage onOpenJob={onOpenJob} />
      )}
    </div>
  );
}

function ControllerOnlyStorage({ onOpenJob }: { onOpenJob?: (jobId: string) => void }) {
  const storage = useNodeStorage(undefined);
  return <StorageOverview storage={storage} onOpenJob={onOpenJob} />;
}

function ResourceBrowser({ node, nodes, select, onOpenJob }: {
  node: Node;
  nodes: Node[];
  select: (id: string) => void;
  onOpenJob?: (jobId: string) => void;
}) {
  const { t } = useI18n();
  const r = t.resources;
  const feedback = useFeedback();
  const [location, navigate] = useState<ResourceLocation>({ node: node.id, scope: 'project', parts: [] });
  const [sectionTab, setSectionTab] = useState<'project' | 'shared' | 'storage'>('project');
  const [controllerStorage, setControllerStorage] = useState(false);

  const { scope, parts } = location;
  const projects = scope === 'project' && !parts.length;
  const online = node.status === 'online';
  const { atRoot, current, references, loadingFiles, loadingRefs, refresh, showSizes } = useDirectory(location, online);
  const activeStorageNode = sectionTab === 'storage' && controllerStorage ? undefined : node;
  const storage = useNodeStorage(activeStorageNode);

  const [busy, setBusy] = useState('');
  const [create, setCreate] = useState(false);
  const [dialog, setDialog] = useState<{ entry?: ExternalResource }>();
  const [search, setSearch] = useState('');
  const fileInput = useRef<HTMLInputElement>(null);
  const referenceActions = useReferenceActions(node, mutate, setBusy);
  const rows = useMemo(
    () => resourceRows(location, current?.entries ?? [], references?.entries ?? []),
    [location, current?.entries, references?.entries],
  );
  const visible = filterResourceRows(rows, search, projects ? references?.entries : undefined);

  function enter(target: ResourceLocation) {
    setSearch('');
    navigate(target);
  }

  function openResourceFromStorage(target: { scope: 'project' | 'shared'; parts: string[] }) {
    setControllerStorage(false);
    setSectionTab(target.scope);
    enter({ node: node.id, scope: target.scope, parts: target.parts });
  }

  function save(entry: ExternalRegistration) {
    void mutate(async () => {
      await api.saveExternal(node.id, entry);
      setDialog(undefined);
      setSearch('');
      if (projects) enter({ ...location, parts: [entry.project] });
    });
  }

  const copy = (expression: string) => feedback.copy(expression, r.copyPath);

  async function mutate(operation: () => Promise<void>, message = t.app.loading) {
    setBusy(message);
    try {
      await operation();
      storage.reload();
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
    if (exists) return enter(target);
    void mutate(async () => {
      await api.createResourceFolder(target);
      setSearch('');
      if (projects) enter(target);
    });
  }

  function upload(file: File) {
    const name = file.name;
    if (rows.some((entry) => entry.name === name)) {
      feedback.error(interpolate(r.exists, { name }));
      return;
    }
    void mutate(async () => {
      await api.uploadResource({ ...location, parts: [...parts, name] }, file);
      setSearch('');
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

  const loading = loadingFiles || loadingRefs;
  const locked = !!busy || loadingFiles || !current?.entries;
  const refsLocked = !!busy || loadingRefs || !references?.entries;
  const root = scope === 'project' ? r.projects : r.shared;
  const goUp = (count: number) => enter({ ...location, parts: parts.slice(0, count) });
  const isDeepFolder = parts.length > (scope === 'project' ? 1 : 0);
  const selectValue = sectionTab === 'storage' && controllerStorage ? CONTROLLER_TARGET : node.id;

  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <Select
          value={selectValue}
          disabled={!!busy}
          onValueChange={(value) => {
            if (value === CONTROLLER_TARGET) {
              setControllerStorage(true);
            } else {
              setControllerStorage(false);
              select(value);
            }
          }}
        >
          <SelectTrigger
            aria-label={sectionTab === 'storage' ? t.storage.target : r.node}
            className="min-w-0 flex-1 bg-[var(--bg-surface)] max-w-56 @max-[360px]:basis-full @max-[360px]:max-w-none"
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent className="max-w-[calc(100vw-2rem)]">
            {nodes.map((n) => (
              <SelectItem key={n.id} value={n.id}>
                <span className="inline-flex max-w-full items-center gap-1.5 align-middle">
                  <Server className="size-3.5 shrink-0 text-[var(--text-muted)]" />
                  <span className="truncate">{n.id}</span>
                  {n.status !== 'online' && <span className="text-[var(--text-muted)]">{t.status[n.status]}</span>}
                </span>
              </SelectItem>
            ))}
            {sectionTab === 'storage' && (
              <SelectItem value={CONTROLLER_TARGET}>
                <span className="inline-flex max-w-full items-center gap-1.5 align-middle">
                  <HardDrive className="size-3.5 shrink-0 text-[var(--text-muted)]" />
                  <span className="truncate">{t.storage.controller}</span>
                </span>
              </SelectItem>
            )}
          </SelectContent>
        </Select>

        <Tabs
          className="@max-[360px]:w-full"
          value={sectionTab}
          onValueChange={(next) => {
            if (next !== 'project' && next !== 'shared' && next !== 'storage') return;
            setSectionTab(next);
            if (next === 'project' || next === 'shared') {
              setControllerStorage(false);
              enter({ node: node.id, scope: next, parts: [] });
            }
          }}
        >
          <TabsList className="@max-[360px]:w-full @max-[360px]:[&>button]:flex-1">
            <TabsTrigger value="project" disabled={!!busy}>{r.projects}</TabsTrigger>
            <TabsTrigger value="shared" disabled={!!busy}>{r.shared}</TabsTrigger>
            <TabsTrigger value="storage" disabled={!!busy}>{r.storageTab}</TabsTrigger>
          </TabsList>
        </Tabs>

        {sectionTab !== 'storage' && (
          <div className="ml-auto flex items-center justify-end gap-2 @max-[930px]:w-full @max-[430px]:gap-1">
            <div className="flex items-center gap-1 @max-[930px]:mr-auto">
              {storage.scanning && (
                <span className="inline-flex items-center gap-1.5 rounded-md bg-[var(--bg-subtle)] px-2 py-1 text-[11px] text-[var(--text-secondary)]">
                  <LoaderCircle className="size-3 shrink-0 motion-safe:animate-spin text-[var(--accent)]" />
                  <span className="@max-[480px]:hidden">{t.storage.scanning}</span>
                </span>
              )}
              {!storage.scanning && storage.snapshot?.stale && online && (
                <Button
                  variant="ghost"
                  size="xs"
                  className="text-[11px] text-[var(--warning-text)] hover:text-[var(--warning-text)]"
                  onClick={storage.toggleScan}
                >
                  <RefreshCw className="size-3" />
                  <span className="@max-[480px]:hidden">{t.storage.refresh}</span>
                </Button>
              )}
              <Hint text={t.app.refresh}>
                <Button variant="ghost" size="icon" aria-label={t.app.refresh} disabled={loading || !!busy} onClick={refresh}>
                  <RefreshCw className={`size-3.5 ${loading ? 'motion-safe:animate-spin' : ''}`} />
                </Button>
              </Hint>
              {!locked && current?.entries?.some((entry) => entry.is_dir) && (isDeepFolder || !storage.snapshot) && (
                <FolderSizes location={location} onLoad={showSizes} />
              )}
            </div>
            {atRoot && (
              <Button
                variant={online ? 'outline' : 'default'}
                disabled={refsLocked}
                className="@max-[430px]:px-2"
                onClick={() => setDialog({})}
              >
                <Link2 className="size-3.5" />{r.register}
              </Button>
            )}
            {online && (
              <Hint text={projects ? r.newProject : r.newFolder}>
                <Button
                  variant={projects ? 'default' : 'outline'}
                  disabled={locked}
                  className="@max-[430px]:px-2"
                  aria-label={projects ? r.newProject : r.newFolder}
                  onClick={() => setCreate(true)}
                >
                  <FolderPlus className="size-3.5" />
                  <span className={projects ? '' : '@max-[430px]:hidden'}>{projects ? r.newProject : r.newFolder}</span>
                </Button>
              </Hint>
            )}
            {online && !projects && (
              <>
                <input
                  type="file"
                  hidden
                  ref={fileInput}
                  onChange={(e) => {
                    const file = e.target.files?.[0];
                    e.target.value = '';
                    if (file) upload(file);
                  }}
                />
                <Hint text={r.upload}>
                  <Button disabled={locked} aria-label={r.upload} className="@max-[430px]:px-2" onClick={() => fileInput.current?.click()}>
                    <Upload className="size-3.5" /><span className="@max-[340px]:hidden">{r.upload}</span>
                  </Button>
                </Hint>
              </>
            )}
          </div>
        )}
      </div>

      {sectionTab === 'storage' ? (
        <StorageOverview
          node={controllerStorage ? undefined : node}
          storage={storage}
          onOpenJob={onOpenJob}
          onOpenResource={controllerStorage ? undefined : openResourceFromStorage}
        />
      ) : (
        <>
          <div className="flex flex-wrap items-center justify-between gap-2">
            {!projects && (
              <nav aria-label={r.path} className="flex min-w-0 items-center gap-1 text-xs text-[var(--text-secondary)]">
                {parts.length > 0 && (
                  <Hint text={t.jobDetail.upOneLevel}>
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      className="shrink-0"
                      disabled={!!busy}
                      aria-label={t.jobDetail.upOneLevel}
                      onClick={() => goUp(parts.length - 1)}
                    >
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
                          {part}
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
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    className="shrink-0"
                    aria-label={r.copy}
                    onClick={() => copy(resourceExpression(location))}
                  >
                    <Copy className="size-3.5" />
                  </Button>
                </Hint>
                {atRoot && <InfoTip label="TARMAC_RESOURCES" text={r.usage} />}
              </nav>
            )}
            {(!!rows.length || !!search) && (
              <div className="relative w-full @min-[550px]:max-w-64">
                <Search className="pointer-events-none absolute left-2.5 top-2 size-4 text-[var(--text-muted)]" />
                <Input
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                  aria-label={r.search}
                  placeholder={r.search}
                  className="bg-[var(--bg-surface)] px-8"
                />
                {search && (
                  <Button
                    size="icon-sm"
                    variant="ghost"
                    className="absolute right-0.5 top-0.5"
                    aria-label={t.batches.clearSearch}
                    onClick={() => setSearch('')}
                  >
                    <X className="size-3.5" />
                  </Button>
                )}
              </div>
            )}
          </div>

          {!online && <p className="text-xs text-[var(--text-muted)]">{r.offline}</p>}
          {busy && (
            <div role="status" className="flex items-center gap-2 text-xs text-[var(--text-secondary)]">
              <LoaderCircle className="size-4 shrink-0 motion-safe:animate-spin" />
              <span className="truncate">{busy}</span>
            </div>
          )}
          {current?.error && <Alert className="[overflow-wrap:anywhere]">{r.filesError} · {current.error}</Alert>}
          {references?.error && <Alert className="[overflow-wrap:anywhere]">{r.referencesError} · {references.error}</Alert>}
          {loading && !rows.length ? <LoadingState /> : (rows.length > 0 || (!current?.error && !references?.error && online)) && (
            <Card className="overflow-hidden">
              <ResourceList
                location={location}
                rows={visible}
                filtered={!!search}
                sizes={!!current?.sizes}
                snapshot={storage.snapshot}
                disabled={locked}
                refsDisabled={refsLocked}
                onEnter={enter}
                onCopy={copy}
                onDelete={remove}
                onEdit={(entry) => setDialog({ entry })}
                {...referenceActions}
              />
            </Card>
          )}
          {create && online && (
            <FolderDialog projects={projects} entries={rows} onClose={() => setCreate(false)} onSubmit={makeFolder} />
          )}
          {dialog && (
            <ExternalDialog
              entry={dialog.entry}
              entries={references?.entries ?? []}
              files={current?.entries ?? []}
              project={scope === 'project' ? parts[0] : ''}
              saving={!!busy}
              onSave={save}
              onClose={() => setDialog(undefined)}
            />
          )}
        </>
      )}
    </>
  );
}
