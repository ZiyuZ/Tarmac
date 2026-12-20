// Breadcrumbs include the project name, but a job and the API see a path
// relative to that project's root. The projects index has no writable path.
export interface ResourceLocation {
  node: string;
  scope: 'project' | 'shared';
  parts: string[];
}

export interface ResourceEntry {
  name: string;
  is_dir: boolean;
  size: number;
  mod_time: number;
  token?: string;
}

export function resourceURL({ node, scope, parts }: ResourceLocation, action?: { sizes: '1' } | { download: '1' } | { mkdir: '1' } | { token: string }) {
  const query = new URLSearchParams();
  if (scope === 'project' && !parts.length) {
    query.set('scope', 'projects');
  } else {
    query.set('scope', scope);
    if (scope === 'project') query.set('project', parts[0]);
    query.set('path', (scope === 'project' ? parts.slice(1) : parts).join('/'));
  }
  if (action) for (const [key, value] of Object.entries(action)) query.set(key, value);
  return `/api/nodes/${encodeURIComponent(node)}/resources?${query}`;
}

export function resourceExpression({ scope, parts }: ResourceLocation) {
  if (scope === 'project' && !parts.length) return '';
  const root = scope === 'project' ? '$TARMAC_PROJECT_RESOURCES_DIR' : '$TARMAC_RESOURCES_DIR';
  const path = (scope === 'project' ? parts.slice(1) : parts).join('/');
  // Quote a single shell argument. Only the root variable should expand.
  return '"' + root + (path ? '/' + path.replace(/["$\\`]/g, '\\$&') : '') + '"';
}

export function validResourceName(name: string, project: boolean) {
  if (!name || name.trim() !== name || name.endsWith('.') || name.startsWith('.tarmac-upload-')) return false;
  if (/[\\/:\0\r\n]/.test(name)) return false;
  return !project || (/^[a-zA-Z0-9._-]+$/.test(name) && !name.startsWith('-') && !name.endsWith('-'));
}

// External references live on the controller, independent of worker storage.
export interface ExternalResource {
  project: string;
  name: string;
  path: string;
  token: string;
}

export type ExternalRegistration = Omit<ExternalResource, 'token'> & { token?: string };

export function externalURL(node: string) {
  return `/api/nodes/${encodeURIComponent(node)}/resources/external`;
}

export function validExternalPath(path: string) {
  const parts = path.split('/');
  return path.startsWith('/') && !/\p{Cc}/u.test(path) &&
    !parts.includes('..') && parts.some(part => part && part !== '.');
}

export interface ResourceRow {
  name: string;
  // A project with only references has no folder metadata on the worker.
  managed?: ResourceEntry;
  reference?: ExternalResource;
}

export function resourceRows(location: ResourceLocation, files: ResourceEntry[], references: ExternalResource[]) {
  const { scope, parts } = location;
  const project = scope === 'project' ? parts[0] : '';
  const index = project === undefined;
  const root = parts.length === (scope === 'project' ? 1 : 0);
  const rows: ResourceRow[] = files.map(managed => ({ name: managed.name, managed }));
  if (index) {
    const projects = new Set(files.map(file => file.name));
    for (const ref of references) {
      if (!ref.project) continue;
      if (!projects.has(ref.project)) {
        projects.add(ref.project);
        rows.push({ name: ref.project });
      }
    }
  } else if (root) {
    for (const ref of references) {
      if (ref.project === project) rows.push({ name: ref.name, reference: ref });
    }
  }
  const folder = (row: ResourceRow) => index || row.managed?.is_dir;
  return rows.sort((a, b) => Number(!!folder(b)) - Number(!!folder(a)) || a.name.localeCompare(b.name));
}

export function filterResourceRows(rows: ResourceRow[], search = '', projectRefs?: ExternalResource[]) {
  const query = search.trim().toLowerCase();
  if (!query) return rows;
  const matches = (value: string) => value.toLowerCase().includes(query);
  const matchingProjects = new Set<string>();
  for (const ref of projectRefs ?? []) {
    if (ref.project && (matches(ref.name) || matches(ref.path))) matchingProjects.add(ref.project);
  }
  return rows.filter(row => matches(row.name) || matchingProjects.has(row.name) ||
    (row.reference && matches(row.reference.path)));
}
