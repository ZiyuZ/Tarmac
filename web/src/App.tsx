import { useSystemSettings } from './hooks/useSystemSettings';
import { usePreviewPopover } from './hooks/usePreviewPopover';
import { useFeedback } from './components/ui/feedback';
import { installState, installWebApp, subscribeInstall } from './pwa';
import {
  Component,
  type ReactNode,
  lazy,
  Suspense,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  useTransition,
  useSyncExternalStore,
} from 'react';
import {
  Bell,
  Cpu,
  Globe,
  Layers,
  LoaderCircle,
  Moon,
  PanelLeftClose,
  PanelLeftOpen,
  Server,
  Settings,
  Sun,
} from 'lucide-react';
import { api } from './api';
import { interpolate, useI18n } from './i18n';
import type { Batch, Job, JobProgressEvent, Node, Notifier } from './types';
import { useTheme } from './hooks/useTheme';
import { useGlobalSSE } from './hooks/useSSE';
import { CommandPalette } from './components/CommandPalette';
import { JobDetailView } from './components/JobDetailView';
import { BatchesView } from './components/BatchesView';
import { NewJobModal } from './components/NewJobModal';
import { Badge } from './components/ui/badge';
import { Button } from './components/ui/button';
import { Popover, PopoverContent, PopoverTrigger } from './components/ui/popover';
import { Tooltip, TooltipContent, TooltipTrigger } from './components/ui/tooltip';
import { Alert } from './components/ui/alert';
import { LoadingState } from './components/ui/loading-state';

const SettingsView = lazy(() =>
  import('./components/SettingsView').then((m) => ({ default: m.SettingsView })),
);

const NotifiersView = lazy(() =>
  import('./components/NotifiersView').then((m) => ({ default: m.NotifiersView })),
);

const NodesView = lazy(() =>
  import('./components/NodesView').then((m) => ({ default: m.NodesView })),
);

type NavTab = 'batches' | 'nodes' | 'notifiers' | 'settings';
const SIDEBAR_KEY = 'tarmac-sidebar-collapsed';

class ViewBoundary extends Component<{ route: NavTab; children: ReactNode; fallback: ReactNode }> {
  state = { failed: false };

  static getDerivedStateFromError() {
    return { failed: true };
  }

  componentDidUpdate(previous: Readonly<{ route: NavTab }>) {
    if (this.state.failed && previous.route !== this.props.route) this.setState({ failed: false });
  }

  render() {
    return this.state.failed ? this.props.fallback : this.props.children;
  }
}

export function App() {
  const { theme, setTheme, toggle: toggleTheme } = useTheme();
  const { lang, toggleLang, t } = useI18n();
  const [pending, transition] = useTransition();
  const [nav, navigate] = useState<NavTab>('batches');
  const setNav = (next: NavTab) => transition(() => navigate(next));
  const [sidebarCollapsed, setSidebarCollapsed] = useState<boolean>(() => {
    try {
      const saved = localStorage.getItem(SIDEBAR_KEY);
      if (saved !== null) return saved === 'true';
      return window.innerWidth < 900;
    } catch {
      return false;
    }
  });

  useEffect(() => {
    try {
      localStorage.setItem(SIDEBAR_KEY, String(sidebarCollapsed));
    } catch {
      // ignore
    }
  }, [sidebarCollapsed]);

  const [version, setVersion] = useState('');
  const [batches, setBatches] = useState<Batch[]>([]);
  const [jobs, setJobs] = useState<Job[]>([]);
  const [nodes, setNodes] = useState<Node[]>([]);
  const [notifiers, setNotifiers] = useState<Notifier[]>([]);
  const [ready, setReady] = useState({
    batches: false,
    nodes: false,
    notifiers: false,
    settings: true,
  });
  const refreshId = useRef(0);
  const [failures, setFailures] = useState<Partial<Record<NavTab, string>>>({});
  const error = failures[nav];

  const [selectedJobId, setSelectedJobId] = useState<string | null>(null);
  const [source, setSource] = useState<Job>();
  const [searchRequest, setSearchRequest] = useState(0);
  const [newJobOpen, setNewJobOpen] = useState(false);
  const [newJobBatchId, setNewJobBatchId] = useState<string>('');
  const servicePanel = usePreviewPopover();
  const nodesPanel = usePreviewPopover();
  const { canEdit, receive, setConnected, error: saveError } = useSystemSettings();
  const feedback = useFeedback();
  const install = useSyncExternalStore(subscribeInstall, installState);
  useEffect(() => {
    if (saveError) feedback.error(saveError);
  }, [feedback, saveError]);

  const create = (batchId = '', template?: Job) => {
    setSource(template);
    setNewJobBatchId(batchId);
    setNewJobOpen(true);
  };

  const refreshAll = useCallback(async () => {
    const id = ++refreshId.current;
    setFailures({});
    // A slow optional endpoint must not block the queue or clear a working view.
    async function load<T>(section: NavTab, request: Promise<T>, apply: (value: T) => void) {
      try {
        const data = await request;
        if (id !== refreshId.current) return;
        apply(data);
        setReady((prev) => (prev[section] ? prev : { ...prev, [section]: true }));
      } catch (err) {
        if (id === refreshId.current) {
          setFailures((prev) => ({
            ...prev,
            [section]: err instanceof Error ? err.message : t.app.connectError,
          }));
        }
      }
    }
    await Promise.all([
      load('batches', Promise.all([api.listBatches(), api.listJobs()]), ([b, j]) => {
        setBatches(b);
        setJobs(j);
      }),
      load('nodes', api.listNodes(), setNodes),
      load('notifiers', api.listNotifiers(), setNotifiers),
      api
        .getVersion()
        .then((info) => {
          if (id === refreshId.current) setVersion(info.version);
        })
        .catch(() => {}),
    ]);
  }, [t.app.connectError]);

  useEffect(() => {
    refreshAll();
  }, [refreshAll]);

  const handleNodeUpdated = useCallback((node: Node) => {
    setNodes((prev) => {
      const idx = prev.findIndex((n) => n.id === node.id);
      if (idx === -1) return [...prev, node];
      const next = [...prev];
      next[idx] = node;
      return next;
    });
  }, []);

  const handleBatchUpdated = useCallback((batch: Batch) => {
    setBatches((prev) => {
      const idx = prev.findIndex((b) => b.id === batch.id);
      if (idx === -1) return [batch, ...prev];
      const next = [...prev];
      next[idx] = batch;
      return next;
    });
  }, []);

  const handleJobUpdated = useCallback((job: Job) => {
    setJobs((prev) => {
      const idx = prev.findIndex((j) => j.id === job.id);
      if (idx === -1) return [job, ...prev];
      const next = [...prev];
      next[idx] = job;
      return next;
    });
    setBatches((prev) => {
      if (prev.some((b) => b.id === job.batch_id)) return prev;
      api
        .listBatches()
        .then(setBatches)
        .catch(() => {});
      return prev;
    });
  }, []);

  const handleJobProgress = useCallback((ev: JobProgressEvent) => {
    setJobs((prev) =>
      prev.map((j) =>
        j.id === ev.job_id && ev.execution_id === j.execution_id
          ? { ...j, progress: ev.progress }
          : j,
      ),
    );
  }, []);

  const { connected } = useGlobalSSE({
    onSettingsUpdated: receive,
    onNodeUpdated: handleNodeUpdated,
    onBatchUpdated: handleBatchUpdated,
    onBatchDeleted: (id) => {
      setBatches((prev) => prev.filter((batch) => batch.id !== id));
      setJobs((prev) => prev.filter((job) => job.batch_id !== id));
      if (jobs.some((job) => job.id === selectedJobId && job.batch_id === id)) setSelectedJobId(null);
    },
    onBatchesArchived: (ids) => {
      const archived = new Set(ids);
      setBatches((prev) => prev.map((b) => (archived.has(b.id) ? { ...b, archived: true } : b)));
    },
    onJobUpdated: handleJobUpdated,
    onJobProgress: handleJobProgress,
    onReconnect: refreshAll,
  });

  useEffect(() => setConnected(connected), [connected, setConnected]);

  const selectedJob = useMemo(
    () => jobs.find((j) => j.id === selectedJobId) ?? null,
    [jobs, selectedJobId],
  );

  const runningCount = useMemo(
    () =>
      jobs.filter(
        (j) => j.status === 'running' || j.status === 'syncing' || j.status === 'collecting',
      ).length,
    [jobs],
  );
  const onlineNodes = useMemo(() => nodes.filter((n) => n.status === 'online').length, [nodes]);

  const navItems: {
    id: NavTab;
    label: string;
    icon: typeof Layers;
    badge?: number;
  }[] = [
    {
      id: 'batches',
      label: t.nav.batches,
      icon: Layers,
      badge: runningCount > 0 ? runningCount : undefined,
    },
    {
      id: 'nodes',
      label: t.nav.nodes,
      icon: Cpu,
    },
    {
      id: 'notifiers',
      label: t.nav.notifiers,
      icon: Bell,
    },
    {
      id: 'settings',
      label: t.nav.settings,
      icon: Settings,
    },
  ];

  const activeTitle = navItems.find((item) => item.id === nav)?.label ?? t.app.title;

  return (
    <div className="flex h-dvh w-screen flex-col-reverse overflow-hidden sm:flex-row bg-[var(--bg-canvas)] text-[var(--text-primary)]">
      {/* Collapsible Left Sidebar */}
      <aside
        className={`@container/rail flex shrink-0 overflow-hidden border-t border-[var(--border-hairline)] bg-[var(--bg-surface)] pb-[env(safe-area-inset-bottom)] motion-safe:transition-[width] motion-safe:duration-200 sm:flex-col sm:border-r sm:border-t-0 ${
          sidebarCollapsed ? 'sm:w-14' : 'sm:w-40'
        }`}
      >
        {/* Brand */}
        <div className="hidden h-12 shrink-0 items-center justify-between sm:flex border-b border-[var(--border-hairline)] px-3">
          <div className="flex min-w-0 items-center gap-2.5">
            <div className="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-[var(--action-bg)] text-[var(--action-text)]">
              <svg viewBox="0 0 64 64" fill="none" className="h-5 w-5" aria-hidden="true">
                <rect x="10" y="12" width="44" height="8" rx="3" fill="currentColor" />
                <rect x="28" y="25" width="8" height="11" rx="2.5" fill="currentColor" />
                <rect x="28" y="40" width="8" height="12" rx="2.5" fill="currentColor" />
                <rect
                  x="12"
                  y="25"
                  width="4"
                  height="27"
                  rx="2"
                  fill="currentColor"
                  opacity="0.35"
                />
                <rect
                  x="48"
                  y="25"
                  width="4"
                  height="27"
                  rx="2"
                  fill="currentColor"
                  opacity="0.35"
                />
              </svg>
            </div>
            <span className="hidden truncate text-sm font-semibold tracking-tight @min-[9.5rem]/rail:block">
              {t.app.title}
            </span>
          </div>
        </div>

        {/* Nav Items */}
        <nav className="flex min-h-0 flex-1 gap-1 p-1 sm:flex-col sm:overflow-x-hidden sm:overflow-y-auto sm:p-2">
          {navItems.map((item) => {
            const Icon = item.icon;
            const active = nav === item.id;
            return (
              <Tooltip key={item.id}>
                <TooltipTrigger asChild>
                  <button
                    type="button"
                    aria-label={item.label}
                    aria-current={active ? 'page' : undefined}
                    onClick={() => setNav(item.id)}
                    className={`flex min-w-0 flex-1 items-center gap-2.5 overflow-hidden rounded-lg py-1.5 text-xs max-sm:justify-center sm:w-full sm:flex-none sm:justify-between sm:px-2.5 sm:py-2 font-medium transition-colors cursor-pointer ${
                      active
                        ? 'bg-[var(--bg-subtle)] text-[var(--text-primary)] shadow-xs'
                        : 'text-[var(--text-muted)] hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)]'
                    }`}
                  >
                    <span className="flex min-w-0 flex-col items-center gap-1 sm:flex-row sm:gap-2.5">
                      <Icon className="h-4 w-4 shrink-0" />
                      <span className="max-w-full truncate text-[11px] max-[360px]:text-[10px] sm:text-xs sm:@max-[9.5rem]/rail:hidden">
                        {item.label}
                      </span>
                    </span>
                    {!sidebarCollapsed && item.badge !== undefined && (
                      <span className="hidden rounded-full bg-[var(--accent-soft)] px-1.5 py-0.5 text-[10px] font-semibold tabular-nums text-[var(--accent)] sm:@min-[9.5rem]/rail:block">
                        {item.badge}
                      </span>
                    )}
                  </button>
                </TooltipTrigger>
                {sidebarCollapsed && <TooltipContent side="right">{item.label}</TooltipContent>}
              </Tooltip>
            );
          })}
        </nav>

        {/* Sidebar Footer: Controller Status + Collapse Toggle */}
        <div className="flex shrink-0 items-center sm:block sm:space-y-1 sm:border-t sm:border-[var(--border-hairline)] sm:p-2">
          <Popover {...servicePanel.root}>
            <PopoverTrigger asChild>
              <button
                type="button"
                className="flex h-10 w-full min-w-0 cursor-pointer items-center justify-center gap-2 overflow-hidden rounded-lg px-3 text-[11px] font-medium whitespace-nowrap text-[var(--text-secondary)] transition-colors hover:bg-[var(--bg-hover)] hover:text-[var(--text-primary)] sm:h-8 sm:justify-start sm:px-2.5"
                {...servicePanel.trigger}
                aria-label={t.settings.controllerTitle}
              >
                <span className="flex size-4 shrink-0 items-center justify-center">
                  <span
                    className={`size-2 rounded-full ${
                      connected ? 'bg-emerald-500' : 'bg-amber-500 motion-safe:animate-pulse'
                    }`}
                  />
                </span>
                <span className="hidden shrink-0 sm:@min-[9.5rem]/rail:block">
                  {connected ? t.settings.connected : t.settings.disconnected}
                </span>
                <span className="ml-auto hidden min-w-0 truncate font-mono text-[10px] text-[var(--text-muted)] sm:@min-[9.5rem]/rail:block">
                  {version}
                </span>
              </button>
            </PopoverTrigger>
            <PopoverContent
              {...servicePanel.panel}
              side="right"
              align="end"
              className="w-72 max-w-[min(18rem,calc(100vw-3.5rem))] p-0"
            >
              <div className="border-b border-[var(--border-hairline)] px-3.5 py-2.5">
                <div className="text-xs font-semibold text-[var(--text-primary)]">
                  {t.settings.controllerTitle}
                </div>
              </div>
              <div className="space-y-2.5 px-3.5 py-3 text-xs">
                <div className="flex items-center justify-between gap-2">
                  <span className="shrink-0 text-[11px] text-[var(--text-muted)]">
                    {t.settings.controllerVersion}
                  </span>
                  <code className="min-w-0 text-right font-mono text-[11px] [overflow-wrap:anywhere]">
                    {version || '—'}
                  </code>
                </div>
                <div className="flex items-center justify-between gap-2">
                  <span className="text-[11px] text-[var(--text-muted)]">
                    {t.settings.endpoint}
                  </span>
                  <code className="text-right font-mono text-[11px] text-[var(--text-primary)] [overflow-wrap:anywhere]">
                    {typeof window !== 'undefined'
                      ? window.location.origin
                      : 'http://127.0.0.1:7700'}
                  </code>
                </div>
                <div className="flex items-center justify-between gap-2">
                  <span className="text-[11px] text-[var(--text-muted)]">
                    {t.settings.sseStatus}
                  </span>
                  <Badge variant={connected ? 'success' : 'warning'}>
                    <span
                      className={`h-1.5 w-1.5 rounded-full ${
                        connected ? 'bg-emerald-500' : 'bg-amber-500 animate-pulse'
                      }`}
                    />
                    {connected ? t.settings.connected : t.settings.disconnected}
                  </Badge>
                </div>
                <div className="flex items-center justify-between gap-2 border-t border-[var(--border-hairline)] pt-2">
                  <span className="text-[11px] text-[var(--text-muted)]">
                    {t.settings.clusterSummary}
                  </span>
                  <span className="text-right text-[11px] tabular-nums text-[var(--text-secondary)]">
                    {interpolate(t.settings.jobsCount, {
                      running: runningCount,
                      total: jobs.length,
                    })}
                  </span>
                </div>
              </div>
            </PopoverContent>
          </Popover>

          <Tooltip>
            <TooltipTrigger asChild>
              <Button
                variant="ghost"
                size="sm"
                onClick={() => setSidebarCollapsed((c) => !c)}
                aria-label={sidebarCollapsed ? t.app.expandSidebar : t.app.collapseSidebar}
                className="hidden w-full min-w-0 justify-start overflow-hidden sm:inline-flex"
              >
                {sidebarCollapsed ? (
                  <PanelLeftOpen className="size-4 shrink-0" />
                ) : (
                  <>
                    <PanelLeftClose className="size-4 shrink-0" />
                    <span className="hidden min-w-0 truncate @min-[9.5rem]/rail:block">
                      {t.app.collapseSidebar}
                    </span>
                  </>
                )}
              </Button>
            </TooltipTrigger>
            <TooltipContent side="right">
              {sidebarCollapsed ? t.app.expandSidebar : t.app.collapseSidebar}
            </TooltipContent>
          </Tooltip>
        </div>
      </aside>

      {/* Right Column: Fixed Header + Internal Scroll Main */}
      <div className="flex min-w-0 flex-1 flex-col overflow-hidden">
        <header className="flex h-12 shrink-0 items-center justify-between gap-2 border-b border-[var(--border-hairline)] bg-[var(--bg-surface)] px-3 sm:px-5">
          <h1 className="truncate text-sm font-semibold tracking-tight text-[var(--text-primary)]">
            {activeTitle}
          </h1>

          <div className="flex shrink-0 items-center gap-0.5 sm:gap-1">
            <CommandPalette
              jobs={jobs}
              create={() => create()}
              search={() => {
                setNav('batches');
                setSelectedJobId(null);
                setSearchRequest((n) => n + 1);
              }}
              openJob={(id) => {
                setNav('batches');
                setSelectedJobId(id);
              }}
              actions={[
                ...navItems.map((item) => ({
                  label: item.label,
                  run: () => {
                    setNav(item.id);
                    if (item.id === 'batches') setSelectedJobId(null);
                  },
                })),
                { label: t.app.refresh, run: refreshAll },
                ...(canEdit ? [{
                  label: theme === 'light' ? t.app.switchToDark : t.app.switchToLight,
                  run: toggleTheme,
                }] : []),
                ...(install === 'prompt' ? [{
                  label: t.settings.install.title,
                  run: () => { void installWebApp().catch(() => feedback.error(t.settings.install.error)); },
                }] : []),
                ...(selectedJob && nav === 'batches'
                  ? [{ label: t.jobActions.copy, run: () => create('', selectedJob) }]
                  : []),
              ]}
            />
            {/* Nodes Online Summary Popover */}
            <Popover {...nodesPanel.root}>
              <PopoverTrigger asChild>
                <Button
                  variant="ghost"
                  {...nodesPanel.trigger}
                  aria-label={t.app.clusterOverview}
                  size="default"
                  className="px-2"
                >
                  <span
                    className={`h-2 w-2 rounded-full ${
                      onlineNodes > 0 ? 'bg-emerald-500' : 'bg-zinc-400'
                    }`}
                  />
                  <span className="text-xs tabular-nums sm:hidden">
                    {onlineNodes}/{nodes.length}
                  </span>
                  <span className="hidden sm:inline tabular-nums text-[11px]">
                    {interpolate(t.app.nodesOnline, {
                      online: onlineNodes,
                      total: nodes.length,
                    })}
                  </span>
                </Button>
              </PopoverTrigger>
              <PopoverContent {...nodesPanel.panel} className="w-80 p-0">
                <div className="flex items-center justify-between border-b border-[var(--border-hairline)] px-3.5 py-2.5">
                  <span className="text-xs font-semibold text-[var(--text-primary)]">
                    {t.app.clusterOverview}
                  </span>
                  <Button
                    type="button"
                    variant="ghost"
                    size="xs"
                    onClick={() => {
                      nodesPanel.close();
                      setNav('nodes');
                    }}
                  >
                    {t.app.viewAllNodes}
                  </Button>
                </div>
                <div className="max-h-72 divide-y divide-[var(--border-hairline)] overflow-y-auto">
                  {nodes.length === 0 ? (
                    <div className="px-3.5 py-4 text-center text-xs text-[var(--text-muted)]">
                      {t.app.noNodesConfigured}
                    </div>
                  ) : (
                    nodes.map((node) => {
                      const gpuCount = node.gpu_snapshot?.length ?? 0;
                      const vramUsed = (node.gpu_snapshot ?? []).reduce(
                        (s, g) => s + g.memory_used_mb,
                        0,
                      );
                      const vramTotal = (node.gpu_snapshot ?? []).reduce(
                        (s, g) => s + g.memory_total_mb,
                        0,
                      );
                      const avgUtil =
                        gpuCount > 0
                          ? Math.round(
                              (node.gpu_snapshot ?? []).reduce((s, g) => s + g.utilization, 0) /
                                gpuCount,
                            )
                          : 0;

                      return (
                        <button
                          key={node.id}
                          type="button"
                          onClick={() => {
                            nodesPanel.close();
                            setNav('nodes');
                          }}
                          className="w-full px-3.5 py-2.5 text-left transition-colors hover:bg-[var(--bg-hover)]/60 cursor-pointer"
                        >
                          <div className="flex items-center justify-between gap-2">
                            <span className="flex min-w-0 items-center gap-1.5 font-mono text-xs font-medium text-[var(--text-primary)] [overflow-wrap:anywhere]">
                              <span
                                className={`h-1.5 w-1.5 rounded-full ${
                                  node.status === 'online'
                                    ? 'bg-emerald-500'
                                    : node.status === 'error'
                                      ? 'bg-rose-500'
                                      : 'bg-zinc-400'
                                }`}
                              />
                              <Server className="h-3 w-3 text-[var(--text-muted)]" />
                              {node.id}
                            </span>
                            <span className="tabular-nums font-mono text-[10px] text-[var(--text-muted)]">
                              {t.status[node.status] ?? node.status}
                            </span>
                          </div>
                          <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-0.5 tabular-nums font-mono text-[10px] text-[var(--text-secondary)]">
                            {node.cpu_percent !== undefined && (
                              <span>
                                {t.nodes.cpu} {node.cpu_percent.toFixed(0)}%
                              </span>
                            )}
                            {node.mem_total_mb ? (
                              <span>
                                {t.nodes.ram}{' '}
                                {(node.mem_used_mb ?? 0) > 0
                                  ? ((node.mem_used_mb ?? 0) / 1024).toFixed(1)
                                  : '0.0'}
                                /{(node.mem_total_mb / 1024).toFixed(1)}G
                              </span>
                            ) : null}
                            {gpuCount > 0 && (
                              <span>
                                GPU {(vramUsed / 1024).toFixed(1)}/{(vramTotal / 1024).toFixed(1)}G
                                · {avgUtil}%
                              </span>
                            )}
                          </div>
                        </button>
                      );
                    })
                  )}
                </div>
              </PopoverContent>
            </Popover>

            <span aria-hidden="true" className="mx-1 h-4 w-px bg-[var(--border-hairline)]" />
            <Tooltip>
              <TooltipTrigger asChild>
                <Button
                  variant="ghost"
                  size="default"
                  aria-label={t.app.switchLang}
                  disabled={!canEdit}
                  onClick={toggleLang}
                  className="px-2"
                >
                  <Globe className="hidden h-3.5 w-3.5 sm:block" />
                  <span className="text-[11px]">{lang === 'en' ? '中文' : 'EN'}</span>
                </Button>
              </TooltipTrigger>
              <TooltipContent>{t.app.switchLang}</TooltipContent>
            </Tooltip>

            <Tooltip>
              <TooltipTrigger asChild>
                <Button
                  variant="ghost"
                  size="icon"
                  disabled={!canEdit}
                  onClick={toggleTheme}
                  aria-label={theme === 'light' ? t.app.switchToDark : t.app.switchToLight}
                >
                  {theme === 'light' ? (
                    <Moon className="h-3.5 w-3.5" />
                  ) : (
                    <Sun className="h-3.5 w-3.5" />
                  )}
                </Button>
              </TooltipTrigger>
              <TooltipContent>
                {theme === 'light' ? t.app.switchToDark : t.app.switchToLight}
              </TooltipContent>
            </Tooltip>
          </div>
        </header>

        <main
          aria-busy={pending || (!ready[nav] && !error)}
          className="relative flex min-h-0 flex-1 flex-col overflow-hidden p-2.5 sm:p-5"
        >
          {pending && (
            <LoaderCircle
              aria-label={t.app.loading}
              role="status"
              className="absolute right-3 top-2 z-10 size-4 text-[var(--accent)] motion-safe:animate-spin"
            />
          )}
          {error && (
            <Alert tone="danger" className="mb-3 flex shrink-0 items-center justify-between gap-3">
              <span>{error}</span>
              <Button variant="outline" size="sm" onClick={refreshAll}>
                {t.app.refresh}
              </Button>
            </Alert>
          )}

          {!ready[nav] ? (
            !error && <LoadingState />
          ) : (
            <ViewBoundary
              route={nav}
              fallback={
                <Alert tone="danger" className="flex items-center justify-between gap-3">
                  {t.app.viewError}
                  <Button size="sm" onClick={() => window.location.reload()}>
                    {t.settings.reload}
                  </Button>
                </Alert>
              }
            >
              <Suspense fallback={<LoadingState />}>
                <div className="min-h-0 flex-1 overflow-hidden">
                  {nav === 'batches' && (
                    <div
                      className={`grid h-full min-h-0 gap-4 ${
                        selectedJob ? 'grid-cols-1 xl:grid-cols-[clamp(386px,35%,540px)_minmax(0,1fr)]' : 'grid-cols-1'
                      }`}
                    >
                      <div
                        className={`min-h-0 overflow-hidden ${
                          selectedJob ? 'hidden xl:block' : ''
                        }`}
                      >
                        <BatchesView
                          batches={batches}
                          jobs={jobs}
                          nodes={nodes}
                          connected={connected}
                          selectedJobId={selectedJobId}
                          onSelectJob={(id) => setSelectedJobId(id)}
                          onOpenNewJob={create}
                          searchRequest={searchRequest}
                          onSearchFocused={() => setSearchRequest(0)}
                          onRefresh={refreshAll}
                        />
                      </div>
                      {selectedJob && (
                        <div className="min-h-0 overflow-hidden">
                          <JobDetailView
                            key={selectedJob.id}
                            job={selectedJob}
                            purgePending={batches.find((b) => b.id === selectedJob.batch_id)?.purge_pending}
                            node={nodes.find((n) => n.id === selectedJob.assigned_node)}
                            connected={connected}
                            onClose={() => setSelectedJobId(null)}
                            onRefresh={refreshAll}
                          />
                        </div>
                      )}
                    </div>
                  )}

                  {nav === 'nodes' && (
                    <NodesView nodes={nodes} onRefresh={refreshAll} />
                  )}

                  {nav === 'notifiers' && (
                    <NotifiersView notifiers={notifiers} onRefresh={refreshAll} />
                  )}

                  {nav === 'settings' && (
                    <SettingsView theme={theme} onSetTheme={setTheme} />
                  )}
                </div>
              </Suspense>
            </ViewBoundary>
          )}
        </main>
      </div>

      <NewJobModal
        key={source?.id ?? 'blank'}
        source={source}
        open={newJobOpen}
        onClose={() => {
          setNewJobOpen(false);
          setSource(undefined);
        }}
        nodes={nodes}
        notifiers={notifiers}
        defaultBatchId={newJobBatchId}
        onCreated={(job) => {
          setNav('batches');
          handleJobUpdated(job);
          setSelectedJobId(job.id);
        }}
      />
    </div>
  );
}
export default App;
