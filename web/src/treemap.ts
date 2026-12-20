import type { StorageJob, StorageResource, StorageSnapshot } from './types';
import { isTerminalStatus } from './utils.ts';

export type TreemapScope = 'managed' | 'outputs' | 'resources' | 'external';
export type TreemapCategory = 'jobs' | 'project' | 'shared' | 'external' | 'logs' | 'artifacts';

export interface Rect {
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface TreemapRect<T> extends Rect {
  item: T;
  value: number;
}

export interface TreemapNode {
  id: string;
  label: string;
  subtitle?: string;
  bytes: number;
  incomplete?: boolean;
  category: TreemapCategory;
  isDir?: boolean;
  archived?: boolean;
  jobId?: string;
  resourceLocation?: { scope: 'project' | 'shared'; parts: string[] };
  section?: 'outputs' | 'resources';
  resourceScope?: 'project' | 'shared' | 'external';
  children?: TreemapNode[];
}

export interface TreemapLabels {
  managed: string;
  controller: string;
  outputs: string;
  resources: string;
  project: string;
  shared: string;
  external: string;
  logs: string;
  artifacts: string;
  unnamed: string;
  other: (count: number) => string;
}

const MAX_SIBLINGS = 36;

/**
 * Bruls-Huizing-van Wijk squarified treemap layout.
 * Produces non-overlapping rectangles inside `bounds` with near-square aspect ratios.
 */
export function squarify<T>(
  items: readonly T[],
  getValue: (item: T) => number,
  bounds: Rect,
): TreemapRect<T>[] {
  if (bounds.width <= 0 || bounds.height <= 0 || !items.length) return [];
  const entries = items
    .map((item) => ({ item, value: getValue(item) }))
    .filter((entry) => Number.isFinite(entry.value) && entry.value > 0)
    .sort((a, b) => b.value - a.value);
  if (!entries.length) return [];

  const total = entries.reduce((sum, e) => sum + e.value, 0);
  if (total <= 0) return [];

  const areaScale = (bounds.width * bounds.height) / total;
  const scaled = entries.map((e) => ({ ...e, area: e.value * areaScale }));
  const result: TreemapRect<T>[] = [];

  let x = bounds.x;
  let y = bounds.y;
  let w = bounds.width;
  let h = bounds.height;
  let index = 0;

  while (index < scaled.length && w > 0 && h > 0) {
    const shortSide = Math.min(w, h);
    const row: typeof scaled = [scaled[index++]];
    let rowSum = row[0].area;
    let bestWorst = worstAspect(row, rowSum, shortSide);

    while (index < scaled.length) {
      const next = scaled[index];
      row.push(next);
      const nextSum = rowSum + next.area;
      const nextWorst = worstAspect(row, nextSum, shortSide);
      if (nextWorst <= bestWorst) {
        rowSum = nextSum;
        bestWorst = nextWorst;
        index++;
      } else {
        row.pop();
        break;
      }
    }

    if (w >= h) {
      // Lay out a vertical strip on the left
      const stripWidth = h > 0 ? Math.min(w, rowSum / h) : 0;
      let cy = y;
      for (let i = 0; i < row.length; i++) {
        const entry = row[i];
        const cellHeight = i === row.length - 1 ? Math.max(0, y + h - cy) : (stripWidth > 0 ? entry.area / stripWidth : 0);
        result.push({
          item: entry.item,
          value: entry.value,
          x,
          y: cy,
          width: stripWidth,
          height: cellHeight,
        });
        cy += cellHeight;
      }
      x += stripWidth;
      w = Math.max(0, w - stripWidth);
    } else {
      // Lay out a horizontal strip at the top
      const stripHeight = w > 0 ? Math.min(h, rowSum / w) : 0;
      let cx = x;
      for (let i = 0; i < row.length; i++) {
        const entry = row[i];
        const cellWidth = i === row.length - 1 ? Math.max(0, x + w - cx) : (stripHeight > 0 ? entry.area / stripHeight : 0);
        result.push({
          item: entry.item,
          value: entry.value,
          x: cx,
          y,
          width: cellWidth,
          height: stripHeight,
        });
        cx += cellWidth;
      }
      y += stripHeight;
      h = Math.max(0, h - stripHeight);
    }
  }

  return result;
}

function worstAspect(row: readonly { area: number }[], sum: number, side: number): number {
  if (!row.length || sum <= 0 || side <= 0) return Infinity;
  let minArea = Infinity;
  let maxArea = 0;
  for (const r of row) {
    if (r.area < minArea) minArea = r.area;
    if (r.area > maxArea) maxArea = r.area;
  }
  if (minArea <= 0) return Infinity;
  const s2 = side * side;
  const sum2 = sum * sum;
  return Math.max((s2 * maxArea) / sum2, sum2 / (s2 * minArea));
}

function capChildren(
  children: TreemapNode[],
  parentId: string,
  category: TreemapCategory,
  labels: TreemapLabels,
): TreemapNode[] {
  const positive = children.filter((c) => c.bytes > 0).sort((a, b) => b.bytes - a.bytes || a.label.localeCompare(b.label));
  if (positive.length <= MAX_SIBLINGS) return positive;
  const head = positive.slice(0, MAX_SIBLINGS - 1);
  const tail = positive.slice(MAX_SIBLINGS - 1);
  const tailBytes = tail.reduce((acc, n) => acc + n.bytes, 0);
  const tailIncomplete = tail.some((n) => n.incomplete);
  head.push({
    id: `${parentId}/__other__`,
    label: labels.other(tail.length),
    bytes: tailBytes,
    incomplete: tailIncomplete,
    category,
    children: tail,
  });
  return head;
}

function buildJobsBranch(
  jobs: readonly StorageJob[],
  category: 'jobs' | 'logs' | 'artifacts',
  idPrefix: string,
  label: string,
  labels: TreemapLabels,
  pickBytes: (j: StorageJob) => number,
): TreemapNode {
  const byProject = new Map<string, StorageJob[]>();
  for (const job of jobs) {
    if (pickBytes(job) <= 0) continue;
    const key = job.project || '';
    const list = byProject.get(key);
    if (list) list.push(job);
    else byProject.set(key, [job]);
  }

  const projectNodes: TreemapNode[] = [];
  for (const [proj, projJobs] of byProject) {
    const byBatch = new Map<string, StorageJob[]>();
    for (const j of projJobs) {
      const list = byBatch.get(j.batch_id);
      if (list) list.push(j);
      else byBatch.set(j.batch_id, [j]);
    }
    const batchNodes: TreemapNode[] = [];
    for (const [batchId, batchJobs] of byBatch) {
      const jobNodes: TreemapNode[] = batchJobs.map((j) => ({
        id: `${idPrefix}/job/${j.job_id}`,
        label: j.name || j.job_id,
        subtitle: j.name && j.name !== j.job_id ? j.job_id : undefined,
        bytes: pickBytes(j),
        incomplete: !!j.error,
        category,
        archived: j.archived,
        jobId: j.job_id,
        section: 'outputs',
      }));
      const batchBytes = jobNodes.reduce((s, n) => s + n.bytes, 0);
      batchNodes.push({
        id: `${idPrefix}/batch/${proj}/${batchId}`,
        label: batchId,
        bytes: batchBytes,
        incomplete: jobNodes.some((n) => n.incomplete),
        category,
        archived: batchJobs.every((j) => j.archived),
        section: 'outputs',
        children: capChildren(jobNodes, `${idPrefix}/batch/${proj}/${batchId}`, category, labels),
      });
    }
    const projBytes = batchNodes.reduce((s, n) => s + n.bytes, 0);
    const projLabel = proj || labels.unnamed;
    projectNodes.push({
      id: `${idPrefix}/proj/${proj}`,
      label: projLabel,
      bytes: projBytes,
      incomplete: batchNodes.some((n) => n.incomplete),
      category,
      archived: projJobs.every((j) => j.archived || isTerminalStatus(j.status) && j.archived),
      section: 'outputs',
      children: capChildren(batchNodes, `${idPrefix}/proj/${proj}`, category, labels),
    });
  }

  const totalBytes = projectNodes.reduce((s, n) => s + n.bytes, 0);
  return {
    id: idPrefix,
    label,
    bytes: totalBytes,
    incomplete: jobs.some((j) => !!j.error),
    category,
    section: 'outputs',
    children: capChildren(projectNodes, idPrefix, category, labels),
  };
}

function buildProjectResourcesBranch(
  resources: readonly StorageResource[],
  labels: TreemapLabels,
  scopeError?: string,
): TreemapNode {
  const byProject = new Map<string, StorageResource[]>();
  for (const item of resources) {
    if (item.scope !== 'project' || item.bytes <= 0) continue;
    const key = item.project || item.name;
    const list = byProject.get(key);
    if (list) list.push(item);
    else byProject.set(key, [item]);
  }

  const projectNodes: TreemapNode[] = [];
  for (const [proj, items] of byProject) {
    const itemNodes: TreemapNode[] = items.map((item) => ({
      id: `res/project/${proj}/${item.name}`,
      label: item.name,
      bytes: item.bytes,
      incomplete: !!item.error,
      category: 'project',
      isDir: item.is_dir,
      resourceLocation: item.is_dir
        ? { scope: 'project', parts: [proj, item.name] }
        : { scope: 'project', parts: [proj] },
      section: 'resources',
      resourceScope: 'project',
    }));
    const projBytes = itemNodes.reduce((s, n) => s + n.bytes, 0);
    projectNodes.push({
      id: `res/project/${proj}`,
      label: proj,
      bytes: projBytes,
      incomplete: itemNodes.some((n) => n.incomplete),
      category: 'project',
      isDir: true,
      resourceLocation: { scope: 'project', parts: [proj] },
      section: 'resources',
      resourceScope: 'project',
      children: capChildren(itemNodes, `res/project/${proj}`, 'project', labels),
    });
  }

  const totalBytes = projectNodes.reduce((s, n) => s + n.bytes, 0);
  return {
    id: 'res/project',
    label: labels.project,
    bytes: totalBytes,
    incomplete: !!scopeError || resources.some((r) => r.scope === 'project' && !!r.error),
    category: 'project',
    section: 'resources',
    resourceScope: 'project',
    children: capChildren(projectNodes, 'res/project', 'project', labels),
  };
}

function buildSharedResourcesBranch(
  resources: readonly StorageResource[],
  labels: TreemapLabels,
  scopeError?: string,
): TreemapNode {
  const items: TreemapNode[] = resources
    .filter((item) => item.scope === 'shared' && item.bytes > 0)
    .map((item) => ({
      id: `res/shared/${item.name}`,
      label: item.name,
      bytes: item.bytes,
      incomplete: !!item.error,
      category: 'shared',
      isDir: item.is_dir,
      resourceLocation: item.is_dir
        ? { scope: 'shared', parts: [item.name] }
        : { scope: 'shared', parts: [] },
      section: 'resources',
      resourceScope: 'shared',
    }));
  const totalBytes = items.reduce((s, n) => s + n.bytes, 0);
  return {
    id: 'res/shared',
    label: labels.shared,
    bytes: totalBytes,
    incomplete: !!scopeError || resources.some((r) => r.scope === 'shared' && !!r.error),
    category: 'shared',
    section: 'resources',
    resourceScope: 'shared',
    children: capChildren(items, 'res/shared', 'shared', labels),
  };
}

function buildExternalBranch(
  resources: readonly StorageResource[],
  labels: TreemapLabels,
  scopeError?: string,
): TreemapNode {
  const byGroup = new Map<string, StorageResource[]>();
  for (const item of resources) {
    if (item.scope !== 'external' || item.bytes <= 0) continue;
    const key = item.project || '';
    const list = byGroup.get(key);
    if (list) list.push(item);
    else byGroup.set(key, [item]);
  }
  const groupNodes: TreemapNode[] = [];
  for (const [proj, items] of byGroup) {
    const itemNodes: TreemapNode[] = items.map((item) => ({
      id: `res/external/${proj}/${item.name}`,
      label: item.name,
      subtitle: proj || labels.shared,
      bytes: item.bytes,
      incomplete: !!item.error,
      category: 'external',
      isDir: item.is_dir,
      resourceLocation: proj ? { scope: 'project', parts: [proj] } : { scope: 'shared', parts: [] },
      section: 'resources',
      resourceScope: 'external',
    }));
    const bytes = itemNodes.reduce((s, n) => s + n.bytes, 0);
    groupNodes.push({
      id: `res/external/${proj || '__shared__'}`,
      label: proj || labels.shared,
      bytes,
      incomplete: itemNodes.some((n) => n.incomplete),
      category: 'external',
      section: 'resources',
      resourceScope: 'external',
      children: capChildren(itemNodes, `res/external/${proj || '__shared__'}`, 'external', labels),
    });
  }
  const totalBytes = groupNodes.reduce((s, n) => s + n.bytes, 0);
  // If there is only a single external group, flatten one level so items show directly.
  const children = groupNodes.length === 1 && groupNodes[0].children
    ? groupNodes[0].children
    : capChildren(groupNodes, 'res/external', 'external', labels);
  return {
    id: 'res/external',
    label: labels.external,
    bytes: totalBytes,
    incomplete: !!scopeError || resources.some((r) => r.scope === 'external' && !!r.error),
    category: 'external',
    section: 'resources',
    resourceScope: 'external',
    children,
  };
}

export function buildStorageTreemap(
  snapshot: StorageSnapshot,
  scope: TreemapScope,
  labels: TreemapLabels,
): TreemapNode {
  const jobs = snapshot.jobs ?? [];
  const resources = snapshot.resources ?? [];

  if (!snapshot.node) {
    const logsNode = buildJobsBranch(jobs, 'logs', 'ctrl/logs', labels.logs, labels, (j) => j.logs_bytes ?? 0);
    const artifactsNode = buildJobsBranch(jobs, 'artifacts', 'ctrl/artifacts', labels.artifacts, labels, (j) => j.artifacts_bytes ?? 0);
    const branches = [logsNode, artifactsNode].filter((n) => n.bytes > 0);
    return {
      id: 'root',
      label: labels.controller,
      bytes: branches.reduce((s, n) => s + n.bytes, 0),
      incomplete: logsNode.incomplete || artifactsNode.incomplete,
      category: 'jobs',
      children: branches,
    };
  }

  const outputsNode = buildJobsBranch(jobs, 'jobs', 'outputs', labels.outputs, labels, (j) => j.bytes);
  const projectResNode = buildProjectResourcesBranch(resources, labels, snapshot.errors?.project);
  const sharedResNode = buildSharedResourcesBranch(resources, labels, snapshot.errors?.shared);
  const externalNode = buildExternalBranch(resources, labels, snapshot.errors?.external);

  if (scope === 'outputs') return outputsNode;
  if (scope === 'external') return externalNode;
  if (scope === 'resources') {
    const branches = [projectResNode, sharedResNode].filter((n) => n.bytes > 0);
    return {
      id: 'resources',
      label: labels.resources,
      bytes: branches.reduce((s, n) => s + n.bytes, 0),
      incomplete: projectResNode.incomplete || sharedResNode.incomplete,
      category: 'project',
      section: 'resources',
      children: branches,
    };
  }

  // 'managed': top-level WizTree overview distinguishing outputs vs project resources vs shared resources.
  const branches = [outputsNode, projectResNode, sharedResNode].filter((n) => n.bytes > 0);
  return {
    id: 'root',
    label: labels.managed,
    bytes: branches.reduce((s, n) => s + n.bytes, 0),
    incomplete: outputsNode.incomplete || projectResNode.incomplete || sharedResNode.incomplete,
    category: 'jobs',
    children: branches,
  };
}

export function resolveTreemapPath(root: TreemapNode, pathIds: readonly string[]): TreemapNode[] {
  const trail: TreemapNode[] = [root];
  let current = root;
  for (const id of pathIds) {
    const next = current.children?.find((c) => c.id === id);
    if (!next) break;
    trail.push(next);
    current = next;
  }
  return trail;
}
