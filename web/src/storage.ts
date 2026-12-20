import type { ResourceLocation, ResourceRow } from './resources';
import type { Node, StorageJob, StorageResource, StorageSnapshot } from './types';
import { formatBytes, isTerminalStatus } from './utils.ts';

export type StorageSection = 'jobs' | StorageResource['scope'];
export type StorageFilter = 'all' | 'active' | 'finished' | 'archived';
export type StorageSort = 'largest' | 'smallest' | 'name';

export interface StorageAmount {
  bytes: number;
  incomplete: boolean;
}

export function formatStorage({ bytes, incomplete }: StorageAmount) {
  if (!incomplete) return formatBytes(bytes);
  return bytes ? '≥ ' + formatBytes(bytes) : '—';
}

export function scanOptions(node?: Pick<Node, 'status' | 'kind'>) {
  return {
    available: !node || node.status === 'online',
    external: node?.kind === 'local' || node?.kind === 'ssh',
  };
}

function sum(rows: { bytes: number; error?: string; incomplete?: boolean }[]): StorageAmount {
  return {
    bytes: rows.reduce((total, row) => total + row.bytes, 0),
    incomplete: rows.some(row => row.error || row.incomplete),
  };
}

export function storageIssue(error: string, labels: { managedOverlap: string; externalOverlap: string }) {
  if (error === 'overlaps managed storage') return labels.managedOverlap;
  if (error === 'overlaps another external resource') return labels.externalOverlap;
  return error;
}

export function storageSummary(snapshot: StorageSnapshot) {
  const jobs = snapshot.jobs ?? [];
  const resources = snapshot.resources ?? [];
  const sections = {
    jobs: sum(jobs),
    project: sum(resources.filter(item => item.scope === 'project')),
    shared: sum(resources.filter(item => item.scope === 'shared')),
    external: sum(resources.filter(item => item.scope === 'external')),
  };
  const issuesByScope = Object.entries(snapshot.errors ?? {}) as [StorageResource['scope'], string][];
  for (const [scope] of issuesByScope) sections[scope].incomplete = true;
  // A registered path can overlap other storage. Never count it towards the managed total.
  const managedResources = sum([sections.project, sections.shared]);
  const total = sum([sections.jobs, sections.project, sections.shared]);
  const logs = jobs.reduce((n, j) => n + (j.logs_bytes ?? 0), 0);
  const artifacts = jobs.reduce((n, j) => n + (j.artifacts_bytes ?? 0), 0);
  const issues = [
    ...issuesByScope.map(([scope, error]) => ({ scope, error })),
    ...jobs.flatMap(j => j.error ? [{ name: `${j.project}/${j.batch_id}/${j.name || j.job_id}`, error: j.error }] : []),
    ...resources.flatMap(item => item.error ? [{ name: item.project ? `${item.project}/${item.name}` : item.name, error: item.error }] : []),
  ];
  return { total, managedResources, sections, logs, artifacts, issues };
}

function compare(sort: StorageSort) {
  return (a: { name: string; bytes: number }, b: { name: string; bytes: number }) => {
    const delta = sort === 'name' ? 0 : sort === 'largest' ? b.bytes - a.bytes : a.bytes - b.bytes;
    return delta || a.name.localeCompare(b.name);
  };
}

function matches(query: string, ...values: string[]) {
  return !query || values.some(value => value.toLowerCase().includes(query));
}

export function storageResources(items: StorageResource[], scope: StorageResource['scope'], search: string, sort: StorageSort) {
  const query = search.trim().toLowerCase();
  return items.filter(item => item.scope === scope && matches(query, item.name, item.project)).sort(compare(sort));
}

export interface StorageProjectGroup extends StorageAmount {
  name: string;
  items: StorageResource[];
}

export function storageProjectGroups(items: StorageResource[], search: string, sort: StorageSort): StorageProjectGroup[] {
  const query = search.trim().toLowerCase();
  const byProject = new Map<string, StorageResource[]>();
  for (const item of items) {
    if (item.scope !== 'project') continue;
    const project = item.project || item.name;
    if (!matches(query, project, item.name)) continue;
    const group = byProject.get(project);
    if (group) group.push(item);
    else byProject.set(project, [item]);
  }
  const order = compare(sort);
  return [...byProject].map(([name, rows]) => ({
    name,
    ...sum(rows),
    items: rows.sort(order),
  })).sort(order);
}

export interface CachedRowSize extends StorageAmount {
  externalBytes?: number;
  externalIncomplete?: boolean;
  error?: string;
}

/**
 * Look up a resource row's cached size from the node's persisted StorageSnapshot.
 * Works for project totals at root, per-item managed folders at depth 1, and
 * registered external references when external scanning has completed.
 */
export function lookupCachedRowSize(
  snapshot: StorageSnapshot | null | undefined,
  location: ResourceLocation,
  row: ResourceRow,
): CachedRowSize | undefined {
  if (!snapshot) return undefined;
  const resources = snapshot.resources ?? [];
  const { scope, parts } = location;

  // Projects index: each row is a project directory (or reference-only project).
  if (scope === 'project' && parts.length === 0) {
    const managedItems = resources.filter(r => r.scope === 'project' && (r.project || r.name) === row.name);
    const extItems = snapshot.external_scanned
      ? resources.filter(r => r.scope === 'external' && r.project === row.name)
      : [];
    const extSum = extItems.length ? sum(extItems) : undefined;
    if (managedItems.length) {
      const m = sum(managedItems);
      return {
        bytes: m.bytes,
        incomplete: m.incomplete || !!snapshot.errors?.project,
        externalBytes: extSum?.bytes,
        externalIncomplete: extSum?.incomplete,
      };
    }
    if (row.managed && !snapshot.errors?.project) {
      return {
        bytes: 0,
        incomplete: false,
        externalBytes: extSum?.bytes,
        externalIncomplete: extSum?.incomplete,
      };
    }
    if (extSum) {
      return {
        bytes: 0,
        incomplete: false,
        externalBytes: extSum.bytes,
        externalIncomplete: extSum.incomplete,
      };
    }
    return undefined;
  }

  // Only top-level items inside a project or shared root are indexed by snapshots.
  const atScopeRoot = parts.length === (scope === 'project' ? 1 : 0);
  if (!atScopeRoot) return undefined;
  const project = scope === 'project' ? parts[0] : '';

  if (row.reference) {
    if (!snapshot.external_scanned) return undefined;
    const match = resources.find(r => r.scope === 'external' && r.project === project && r.name === row.name);
    if (!match) return undefined;
    return { bytes: match.bytes, incomplete: !!match.error, error: match.error };
  }

  if (row.managed?.is_dir) {
    const match = resources.find(r => r.scope === scope && r.project === project && r.name === row.name);
    if (match) {
      return { bytes: match.bytes, incomplete: !!match.error, error: match.error };
    }
  }

  return undefined;
}

function groupBy(rows: StorageJob[], field: 'project' | 'batch_id') {
  const groups = new Map<string, StorageJob[]>();
  for (const row of rows) {
    const key = row[field];
    const group = groups.get(key);
    if (group) group.push(row);
    else groups.set(key, [row]);
  }
  return groups;
}

// Group only matching jobs, so each visible subtotal equals the rows it expands into.
export function storageJobs(jobs: StorageJob[], filter: StorageFilter, search: string, sort: StorageSort) {
  const query = search.trim().toLowerCase();
  const empty = () => ({ count: 0, bytes: 0, incomplete: false });
  const totals = { all: empty(), active: empty(), finished: empty(), archived: empty() };
  const filtered = jobs.filter(job => {
    const group = job.archived ? 'archived' : isTerminalStatus(job.status) ? 'finished' : 'active';
    for (const amount of [totals.all, totals[group]]) {
      amount.count++;
      amount.bytes += job.bytes;
      amount.incomplete ||= !!job.error;
    }
    return (filter === 'all' || filter === group) &&
      matches(query, job.project, job.batch_id, job.job_id, job.name);
  });
  const order = compare(sort);
  const projects = [...groupBy(filtered, 'project')].map(([name, rows]) => {
    const batches = [...groupBy(rows, 'batch_id')].map(([name, group]) => ({
      name, ...sum(group), archived: group.every(j => j.archived), jobs: group.sort(order),
    })).sort(order);
    return { name, ...sum(rows), batches, count: rows.length };
  }).sort(order);
  return { projects, totals };
}
