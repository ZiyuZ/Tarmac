import {
  externalURL, resourceURL, type ExternalRegistration, type ExternalResource,
  type ResourceEntry, type ResourceLocation,
} from './resources';
import { controllerClock } from './clock';
import type {
  ArchiveEntry,
  Batch,
  BatchMetricsSummary,
  BatchPatch,
  CancelBatchResponse,
  CreateJobRequest,
  Job,
  JobMetric,
  JobStatus,
  JobAttempt,
  JobRevision,
  JobPatch,
  Node,
  NodePayload,
  NodeTestResult,
  NodeUsagePoint,
  NotificationLog,
  PurgeResponse,
  Notifier,
  SubmitBatchRequest,
  SettingsPatch,
  StorageSnapshot,
  SystemSettings,
  WorkerFilesListResponse,
  WorkerLogsResponse,
} from './types';

export interface ArchiveViews {
  counts: { batch_id: string; status: JobStatus; name: string; total: number; matched: number };
  selection: ArchiveEntry;
  palette: ArchiveEntry;
  page: Job;
}

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string, readonly jobIds: string[] = []) {
    super(message);
    this.status = status;
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  // Navigation can cancel a read sooner than the timeout.
  let signal = init?.signal;
  if (!init?.method || init.method === 'GET') {
    const timeout = AbortSignal.timeout(30000);
    signal = signal && AbortSignal.any ? AbortSignal.any([signal, timeout]) : signal ?? timeout;
  }
  const res = await fetch(path, {
    ...init,
    signal,
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
  });
  controllerClock.observe(res.headers.get('Tarmac-Time'));
  const text = await res.text();
  let data: unknown = null;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      if (res.ok) throw new ApiError(res.status, 'Invalid JSON response from Tarmac');
      data = text;
    }
  }
  if (!res.ok) {
    const msg =
      typeof data === 'object' && data !== null && 'error' in data
        ? String(data.error)
        : `HTTP ${res.status}`;
    const ids = data && typeof data === 'object' && 'job_ids' in data && Array.isArray(data.job_ids)
      ? data.job_ids.filter((id): id is string => typeof id === 'string') : [];
    throw new ApiError(res.status, msg, ids);
  }
  return data as T;
}

export const api = {
  getVersion: () => request<{ version: string }>('/api/version'),
  // Nodes
  listNodes: () => request<Node[]>('/api/nodes'),
  createNode: (payload: NodePayload) =>
    request<Node>('/api/nodes', { method: 'POST', body: JSON.stringify(payload) }),
  updateNode: (id: string, payload: Partial<NodePayload>) =>
    request<Node>(`/api/nodes/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
  deleteNode: (id: string) =>
    request<{ deleted: string }>(`/api/nodes/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  startNode: (id: string) =>
    request<Node>(`/api/nodes/${encodeURIComponent(id)}/start`, { method: 'POST' }),
  stopNode: (id: string) =>
    request<Node>(`/api/nodes/${encodeURIComponent(id)}/stop`, { method: 'POST' }),
  pauseNode: (id: string) =>
    request<Node>(`/api/nodes/${encodeURIComponent(id)}/pause`, { method: 'POST' }),
  resumeNode: (id: string) =>
    request<Node>(`/api/nodes/${encodeURIComponent(id)}/resume`, { method: 'POST' }),
  setDefaultNode: (id: string) =>
    request<Node>(`/api/nodes/${encodeURIComponent(id)}/default`, { method: 'POST' }),
  getNodeUsage: (id: string, hours = 1) =>
    request<NodeUsagePoint[]>(`/api/nodes/${encodeURIComponent(id)}/usage?hours=${hours}`),
  testNode: (payload: Partial<NodePayload>) =>
    request<NodeTestResult>('/api/nodes/test', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  listSSHHosts: () => request<{ hosts: string[] }>('/api/ssh/hosts'),

  storageSnapshots: (signal: AbortSignal, filter?: { job: string } | { batch: string } | { node: string }) =>
    request<{ snapshots: StorageSnapshot[] }>(filter ? '/api/storage?' + new URLSearchParams(filter) : '/api/storage', { signal }),
  scanStorage: (node: string, external: boolean, signal: AbortSignal) =>
    request<StorageSnapshot>('/api/storage', {
      method: 'POST', body: JSON.stringify({ node, external }), signal,
    }),

  // Resources
  listResources: (location: ResourceLocation, signal: AbortSignal, sizes = false) =>
    request<{ entries: ResourceEntry[] }>(resourceURL(location, sizes ? { sizes: '1' } : undefined), { signal }),
  uploadResource: (location: ResourceLocation, file: File) =>
    request<{ ok: boolean }>(resourceURL(location), {
      method: 'PUT',
      headers: { 'Content-Type': 'application/octet-stream' },
      body: file,
    }),
  createResourceFolder: (location: ResourceLocation) =>
    request<{ ok: boolean }>(resourceURL(location, { mkdir: '1' }), { method: 'PUT' }),
  deleteResource: (location: ResourceLocation, token: string) =>
    request<{ ok: boolean }>(resourceURL(location, { token }), { method: 'DELETE' }),

  listExternal: (node: string, signal: AbortSignal) =>
    request<{ entries: ExternalResource[] }>(externalURL(node), { signal }),
  saveExternal: (node: string, entry: ExternalRegistration) =>
    request<{ ok: boolean }>(externalURL(node), { method: 'PUT', body: JSON.stringify(entry) }),
  removeExternal: (node: string, { project, name, token }: ExternalResource) =>
    request<{ ok: boolean }>(externalURL(node), {
      method: 'DELETE', body: JSON.stringify({ project, name, token }),
    }),

  previewSourceDeletion: (node: string, entry: ExternalResource) =>
    request<{ source_token: string; is_dir: boolean }>(externalURL(node) + '/delete-preview', {
      method: 'POST', body: JSON.stringify(entry),
    }),
  deleteSource: (node: string, entry: ExternalResource, sourceToken: string) =>
    request<{ removed: boolean; is_dir: boolean }>(externalURL(node) + '?delete_source=1', {
      method: 'DELETE', body: JSON.stringify({ ...entry, source_token: sourceToken }),
    }),

  // Batches
  listBatches: (archived?: boolean) => {
    const q = archived === undefined ? '' : `?archived=${archived ? 'true' : 'false'}`;
    return request<Batch[]>(`/api/batches${q}`);
  },
  getBatch: (id: string) =>
    request<{ batch: Batch; jobs: Job[] }>(`/api/batches/${encodeURIComponent(id)}`),
  updateBatch: (id: string, patch: BatchPatch) =>
    request<Batch>(`/api/batches/${encodeURIComponent(id)}`, {
      method: 'PATCH', body: JSON.stringify(patch),
    }),
  getBatchMetricsSummary: (id: string) =>
    request<BatchMetricsSummary>(`/api/batches/${encodeURIComponent(id)}/metrics-summary`),
  previewPurge: (ids: string[], signal: AbortSignal) =>
    request<PurgeResponse>('/api/batches/purge', {
      method: 'POST',
      body: JSON.stringify({ ids, dry_run: true }),
      signal,
    }),
  purgeBatches: (tokens: Record<string, string>, force = false) =>
    request<PurgeResponse>('/api/batches/purge', {
      method: 'POST',
      body: JSON.stringify({ ids: Object.keys(tokens), tokens, force, dry_run: false }),
    }),
  archiveCompleted: (ids: string[]) =>
    request<{ archived: string[]; count: number }>('/api/batches/archive-completed', {
      method: 'POST',
      body: JSON.stringify({ batch_ids: ids }),
    }),
  setBatchPaused: (id: string, paused: boolean) =>
    request<Batch>(`/api/batches/${encodeURIComponent(id)}/${paused ? 'pause' : 'resume'}`, { method: 'POST' }),
  reorderBatch: (id: string, action: 'front' | 'back') =>
    request<void>(`/api/batches/${encodeURIComponent(id)}/reorder`, {
      method: 'POST',
      body: JSON.stringify({ action }),
    }),
  cancelBatch: (id: string, archive = false) =>
    request<CancelBatchResponse>(`/api/batches/${encodeURIComponent(id)}/cancel`, {
      method: 'POST',
      body: JSON.stringify({ source: 'web', archive }),
    }),
  archiveBatch: (id: string) =>
    request<Batch>(`/api/batches/${encodeURIComponent(id)}/archive`, { method: 'POST' }),
  unarchiveBatch: (id: string) =>
    request<Batch>(`/api/batches/${encodeURIComponent(id)}/unarchive`, { method: 'POST' }),
  submitBatch: (payload: SubmitBatchRequest) =>
    request<{ batch_id: string; jobs: Job[] }>('/api/batches/submit', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  archive: <K extends keyof ArchiveViews>(view: K, query: string, signal: AbortSignal) =>
    request<ArchiveViews[K][]>(`/api/jobs?archive=${view}&${query}`, { signal }),

  // Jobs
  listJobs: (params?: { batch_id?: string; status?: string; archived?: boolean }) => {
    const sp = new URLSearchParams();
    if (params?.archived !== undefined) sp.set('archived', params.archived ? '1' : '0');
    if (params?.batch_id) sp.set('batch_id', params.batch_id);
    if (params?.status) sp.set('status', params.status);
    const qs = sp.toString();
    return request<Job[]>(`/api/jobs${qs ? `?${qs}` : ''}`);
  },
  createJob: (payload: CreateJobRequest) =>
    request<Job>('/api/jobs', { method: 'POST', body: JSON.stringify(payload) }),
  getJob: (id: string, signal?: AbortSignal) => request<Job>(`/api/jobs/${encodeURIComponent(id)}`, { signal }),
  updateJob: (id: string, patch: JobPatch) =>
    request<Job>(`/api/jobs/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(patch) }),
  listJobRevisions: (id: string, signal: AbortSignal) =>
    request<JobRevision[]>(`/api/jobs/${encodeURIComponent(id)}/revisions`, { signal }),
  cancelJob: (id: string) =>
    request<Job | { status: string; job_id: string }>(
      `/api/jobs/${encodeURIComponent(id)}/cancel`,
      { method: 'POST', body: JSON.stringify({ source: 'web' }) },
    ),
  requeueJob: (id: string) =>
    request<{ id: string; job_id: string; status: string }>(
      `/api/jobs/${encodeURIComponent(id)}/requeue`,
      { method: 'POST' },
    ),
  restartJob: (id: string) =>
    request<{ id: string; job_id: string; status: string }>(
      `/api/jobs/${encodeURIComponent(id)}/restart`,
      { method: 'POST' },
    ),
  retryJob: (id: string) =>
    request<Job>(`/api/jobs/${encodeURIComponent(id)}/retry`, { method: 'POST' }),
  reorderJob: (id: string, action: 'front' | 'back', scope?: 'batch') =>
    request<void>(`/api/jobs/${encodeURIComponent(id)}/reorder`, {
      method: 'POST',
      body: JSON.stringify({ action, scope }),
    }),
  listJobAttempts: (id: string) => request<JobAttempt[]>(`/api/jobs/${encodeURIComponent(id)}/attempts`),
  getJobLogs: (id: string, offset = 0, attempt?: number) =>
    request<WorkerLogsResponse>(`/api/jobs/${encodeURIComponent(id)}/logs?offset=${offset}${attempt ? `&attempt=${attempt}` : ''}`),
  jobMetricHistoryUrl: (id: string) =>
    `/api/jobs/${encodeURIComponent(id)}/metrics?attempt=all&include_messages=1`,
  getJobMetrics: (
    id: string,
    afterId = 0,
    includeMessages = false,
    attempt: 'current' | 'all' | number = 'current',
  ) =>
    request<JobMetric[]>(
      `/api/jobs/${encodeURIComponent(id)}/metrics?attempt=${attempt}&after_id=${afterId}${includeMessages ? '&include_messages=1' : ''}`,
    ),
  listJobFiles: (id: string, path = '') => {
    const sp = new URLSearchParams();
    if (path) sp.set('path', path);
    const qs = sp.toString();
    return request<WorkerFilesListResponse>(
      `/api/jobs/${encodeURIComponent(id)}/files${qs ? `?${qs}` : ''}`,
    );
  },
  downloadJobFileUrl: (id: string, path: string) =>
    `/api/jobs/${encodeURIComponent(id)}/files?path=${encodeURIComponent(path)}&download=1`,

  // Notifiers
  listNotifiers: () => request<Notifier[]>('/api/notifiers'),
  upsertNotifier: (payload: Notifier) =>
    request<Notifier>('/api/notifiers', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  deleteNotifier: (name: string) =>
    request<{ deleted: string }>(`/api/notifiers/${encodeURIComponent(name)}`, {
      method: 'DELETE',
    }),
  testNotifier: (name: string) =>
    request<{ ok?: boolean; status?: string; error?: string }>(
      `/api/notifiers/${encodeURIComponent(name)}/test`,
      { method: 'POST' },
    ),
  listNotifications: (archived: boolean, limit: number, beforeId?: number) => {
    const query = new URLSearchParams({ archived: String(archived), limit: String(limit) });
    if (beforeId) query.set('before_id', String(beforeId));
    return request<NotificationLog[]>(`/api/notifications?${query}`);
  },
  setNotificationsArchived: (ids: number[], archived: boolean) =>
    request<{ count: number }>('/api/notifications/archive', {
      signal: AbortSignal.timeout(15000),
      method: 'PUT',
      body: JSON.stringify({ ids, archived }),
    }),

  // Settings
  getSettings: () => request<SystemSettings>('/api/settings'),
  updateSettings: (payload: SettingsPatch) =>
    request<SystemSettings>('/api/settings', {
      signal: AbortSignal.timeout(15000),
      method: 'PUT',
      body: JSON.stringify(payload),
    }),
};
