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
