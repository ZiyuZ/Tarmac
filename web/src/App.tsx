import { useSystemSettings } from './hooks/useSystemSettings';
import { ClusterStatus } from './components/ClusterStatus';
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
  useState,
  useTransition,
  useSyncExternalStore,
} from 'react';
import {
  Bell,
  Cpu,
  FolderOpen,
  Globe,
  Layers,
  LoaderCircle,
  Moon,
  PanelLeftClose,
  PanelLeftOpen,
  Settings,
  Sun,
} from 'lucide-react';
import { useI18n } from './i18n';
import type { Job } from './types';
import { createPreference } from './hooks/preference';
import { useTheme } from './hooks/useTheme';
import { useRowActions } from './hooks/useRowActions';
import { api } from './api';
import { ErrorState } from './components/ui/ErrorState';
import { useDashboard } from './hooks/useDashboard';
import { useRoute, type NavTab } from './hooks/useRoute';
import { CommandPalette } from './components/CommandPalette';
import { BatchesView } from './components/BatchesView';

import { Button } from './components/ui/button';
import { Tooltip, TooltipContent, TooltipTrigger } from './components/ui/tooltip';
import { Alert } from './components/ui/alert';
import { LoadingState } from './components/ui/loading-state';

const JobDetailView = lazy(() => import('./components/JobDetailView').then(m => ({ default: m.JobDetailView })));
const NewJobModal = lazy(() => import('./components/NewJobModal').then(m => ({ default: m.NewJobModal })));

const SettingsView = lazy(() =>
  import('./components/SettingsView').then((m) => ({ default: m.SettingsView })),
);

const NotifiersView = lazy(() =>
  import('./components/NotifiersView').then((m) => ({ default: m.NotifiersView })),
);

const NodesView = lazy(() =>
  import('./components/NodesView').then((m) => ({ default: m.NodesView })),
);

const ResourcesView = lazy(() =>
  import('./components/ResourcesView').then((m) => ({ default: m.ResourcesView })),
);

const useSidebarCollapsed = createPreference('tarmac-sidebar-collapsed', window.innerWidth < 900);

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
  const { nav, selectedJobId, setNav: navigateRoute, setSelectedJobId } = useRoute();
  const setNav = (next: NavTab) => transition(() => navigateRoute(next));
  const [sidebarCollapsed, setSidebarCollapsed] = useSidebarCollapsed();

  const {
    version, batches, jobs, nodes, notifiers, ready, failures, connected,
    refreshAll, refreshQueue, refreshNodes, refreshNotifiers, handleJobUpdated,
  } = useDashboard(selectedJobId, () => setSelectedJobId(null));
  const jobActions = useRowActions(refreshQueue);
  const section = nav === 'resources' ? 'nodes' : nav;
  const error = failures[section];

  const [focusBatch, setFocusBatch] = useState<{ id: string; archived?: boolean; seq: number } | null>(null);
  const [source, setSource] = useState<Job>();
  const [searchRequest, setSearchRequest] = useState(0);
  const [newJobOpen, setNewJobOpen] = useState<boolean>();
  const [newJobBatchId, setNewJobBatchId] = useState<string>('');
  const { error: saveError } = useSystemSettings();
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

  const openBatch = useCallback(
    (batchId: string) => {
      const targetBatch = batches.find((b) => b.id === batchId);
      setFocusBatch((prev) => ({
        id: batchId,
        archived: Boolean(targetBatch?.archived),
        seq: (prev?.seq ?? 0) + 1,
      }));
      setNav('batches');
    },
    [batches, setNav],
  );

  useEffect(() => {
    if (nav !== 'batches' || !selectedJobId) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || e.defaultPrevented) return;
      const active = document.activeElement as HTMLElement | null;
      if (active && ['INPUT', 'TEXTAREA', 'SELECT'].includes(active.tagName)) return;
      if (document.querySelector('[role="dialog"]')) return;
      setSelectedJobId(null);
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [nav, selectedJobId, setSelectedJobId]);

  const activeJob = jobs.find(j => j.id === selectedJobId);
  const [archivedJob, setArchivedJob] = useState<Job>();
  const selectedJob = activeJob ?? (archivedJob?.id === selectedJobId ? archivedJob : undefined);
  // Archived jobs live outside the queue snapshot. Drop the selection when
  // another client purges the batch, including while SSE was disconnected.
  const purged = !!selectedJob && !activeJob && !batches.some(b => b.id === selectedJob.batch_id);
  const missingId = ready.batches && !activeJob ? selectedJobId : null;
  useEffect(() => {
    if (!missingId || purged) {
      setArchivedJob(undefined);
      if (purged) setSelectedJobId(null);
      return;
    }
    const controller = new AbortController();
    api.getJob(missingId, controller.signal).then(job => {
      if (!controller.signal.aborted) setArchivedJob(job);
    }).catch(err => {
      if (controller.signal.aborted) return;
      feedback.error(err.message);
      setArchivedJob(undefined);
      setSelectedJobId(null);
    });
    return () => controller.abort();
  }, [missingId, purged, feedback, setSelectedJobId]);

  const runningCount = useMemo(
    () =>
      jobs.filter(
        (j) => j.status === 'running' || j.status === 'syncing' || j.status === 'collecting',
      ).length,
    [jobs],
  );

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
      id: 'resources',
      label: t.nav.resources,
      icon: FolderOpen,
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
                    <span className="relative flex min-w-0 flex-col items-center gap-1 sm:flex-row sm:gap-2.5">
                      <Icon className="h-4 w-4 shrink-0" />
                      {item.badge !== undefined && (
                        <span className="absolute -right-2 -top-1 flex h-4 min-w-4 items-center justify-center rounded-full bg-[var(--accent)] px-1 text-[9px] font-semibold tabular-nums text-white sm:@min-[9.5rem]/rail:hidden">
                          {item.badge}
                        </span>
                      )}
                      <span className="max-w-full truncate text-[11px] max-[360px]:text-[10px] sm:text-xs sm:@max-[9.5rem]/rail:hidden">
                        {item.id === 'notifiers' ? (
                          <>
                            <span className="max-[400px]:hidden">{item.label}</span>
                            <span className="min-[400px]:hidden">{t.nav.shortNotifiers}</span>
                          </>
                        ) : item.label}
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

        <div className="hidden shrink-0 border-t border-[var(--border-hairline)] p-2 sm:block">
          <Tooltip>
            <TooltipTrigger asChild>
              <Button
                variant="ghost"
                size="sm"
                onClick={() => setSidebarCollapsed(!sidebarCollapsed)}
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
              openJob={setSelectedJobId}
              actions={[
                ...navItems.map((item) => ({
                  label: item.label,
                  run: () => {
                    setNav(item.id);
                    if (item.id === 'batches') setSelectedJobId(null);
                  },
                })),
                { label: t.app.refresh, run: refreshAll },
                {
                  label: theme === 'light' ? t.app.switchToDark : t.app.switchToLight,
                  run: toggleTheme,
                },
                ...(install === 'prompt' ? [{
                  label: t.settings.install.title,
                  run: () => { void installWebApp().catch(() => feedback.error(t.settings.install.error)); },
                }] : []),
                ...(selectedJob && nav === 'batches'
                  ? [{ label: t.jobActions.copy, run: () => create('', selectedJob) }]
                  : []),
              ]}
            />
            <ClusterStatus
              connected={connected}
              version={version}
              nodes={ready.nodes && !failures.nodes ? nodes : undefined}
              running={runningCount}
              total={jobs.length}
              onShowNodes={() => setNav('nodes')}
            />

            <Tooltip>
              <TooltipTrigger asChild>
                <Button
                  variant="ghost"
                  size="default"
                  aria-label={t.app.switchLang}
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
          aria-busy={pending || (!ready[section] && !error)}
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
            <ErrorState message={error} retry={refreshAll} />
          )}

          {!ready[section] ? (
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
                          actions={jobActions}
                          batches={batches}
                          notifiers={notifiers}
                          jobs={jobs}
                          nodes={nodes}
                          connected={connected}
                          selectedJobId={selectedJobId}
                          focusBatch={focusBatch}
                          archivedBatchId={!activeJob ? selectedJob?.batch_id : undefined}
                          onSelectJob={(id) => setSelectedJobId(id)}
                          onOpenNewJob={create}
                          searchRequest={searchRequest}
                          onSearchFocused={() => setSearchRequest(0)}
                          onRefresh={refreshQueue}
                        />
                      </div>
                      {selectedJob && (
                        <div className="min-h-0 overflow-hidden">
                          <JobDetailView
                            actions={jobActions}
                            key={selectedJob.id}
                            job={selectedJob}
                            batch={batches.find((b) => b.id === selectedJob.batch_id)}
                            nodes={nodes}
                            connected={connected}
                            onClose={() => setSelectedJobId(null)}
                            onCopyJob={(job) => create('', job)}
                            onRefresh={refreshQueue}
                          />
                        </div>
                      )}
                    </div>
                  )}

                  {nav === 'nodes' && (
                    <NodesView nodes={nodes} onRefresh={refreshNodes} onOpenJob={setSelectedJobId} />
                  )}

                  {nav === 'resources' && (
                    <ResourcesView nodes={nodes} onOpenJob={setSelectedJobId} />
                  )}

                  {nav === 'notifiers' && (
                    <NotifiersView
                      notifiers={notifiers}
                      onRefresh={connected ? undefined : refreshNotifiers}
                      onOpenJob={setSelectedJobId}
                      onOpenBatch={openBatch}
                    />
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

      {newJobOpen !== undefined && (
        <ViewBoundary route={nav} fallback={
          <div className="fixed inset-x-3 top-3 z-50 mx-auto max-w-lg">
            <Alert tone="danger" className="flex items-center justify-between gap-2">
              {t.app.viewError}
              <Button size="sm" onClick={() => window.location.reload()}>{t.settings.reload}</Button>
              <Button size="sm" variant="outline" onClick={() => setNewJobOpen(undefined)}>{t.common.close}</Button>
            </Alert>
          </div>
        }>
          <Suspense fallback={<LoadingState className="fixed inset-x-0 top-0 z-50 bg-[var(--bg-surface)]" variant="logs" />}>
            <NewJobModal
              key={source?.id ?? 'blank'}
              source={source}
              open={newJobOpen}
              onClose={() => setNewJobOpen(false)}
              nodes={nodes}
              notifiers={notifiers}
              batches={batches}
              defaultBatchId={newJobBatchId}
              onCreated={(job) => {
                handleJobUpdated(job);
                setSelectedJobId(job.id);
              }}
            />
          </Suspense>
        </ViewBoundary>
      )}
    </div>
  );
}
export default App;
