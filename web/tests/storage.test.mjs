import assert from 'node:assert/strict';
import test from 'node:test';
import {
  formatStorage,
  lookupCachedRowSize,
  scanOptions,
  storageIssue,
  storageJobs,
  storageProjectGroups,
  storageResources,
  storageSummary,
} from '../src/storage.ts';

const jobs = [
  { job_id: 'j1', batch_id: 'b1', name: 'Train', project: 'Vision', bytes: 10, status: 'succeeded' },
  { job_id: 'j2', batch_id: 'b1', name: 'Index', project: 'Vision', bytes: 20, status: 'running' },
  { job_id: 'j3', batch_id: 'b2', name: 'Test', project: 'Vision', bytes: 60, status: 'blocked', archived: true },
  { job_id: 'j4', batch_id: 'b1', name: 'Collect', project: 'Audio', bytes: 80, status: 'collecting', error: 'missing file' },
  { job_id: 'j5', batch_id: 'b3', name: 'Train', project: 'Audio', bytes: 5, status: 'failed' },
];
const resources = [
  { scope: 'project', project: 'Vision', name: 'dataset', is_dir: true, bytes: 70 },
  { scope: 'project', project: 'Vision', name: 'weights.pt', is_dir: false, bytes: 30 },
  { scope: 'shared', name: 'Data', project: '', is_dir: true, bytes: 30 },
  { scope: 'external', name: 'Copy', project: 'Vision', bytes: 0, error: 'overlaps managed storage' },
  { scope: 'external', name: 'Inputs', project: 'Text', bytes: 8000 },
];

test('managed totals exclude external data and count logs and artifacts exactly once', () => {
  const result = storageSummary({
    jobs: [{ bytes: 80, logs_bytes: 50, artifacts_bytes: 30 }, { bytes: 10, logs_bytes: 10 }],
    resources,
  });
  assert.deepEqual(result.total, { bytes: 220, incomplete: false });
  assert.deepEqual(result.managedResources, { bytes: 130, incomplete: false });
  assert.equal(result.logs, 60);
  assert.equal(result.artifacts, 30);
  assert.deepEqual(result.sections.external, { bytes: 8000, incomplete: true });
  assert.deepEqual(result.issues, [{ name: 'Vision/Copy', error: 'overlaps managed storage' }]);
  const messages = { managedOverlap: 'managed', externalOverlap: 'external' };
  assert.equal(storageIssue(result.issues[0].error, messages), 'managed');
  assert.equal(storageIssue('overlaps another external resource', messages), 'external');
  assert.equal(storageIssue('permission denied', messages), 'permission denied');
});

test('known bytes survive errors at each hierarchy level and distinguish missing data from empty storage', () => {
  const result = storageSummary({ jobs, resources: [{ scope: 'project', name: 'partial', bytes: 30, error: 'denied' }] });
  assert.deepEqual(result.total, { bytes: 205, incomplete: true });
  assert.equal(formatStorage(result.total), '≥ 205 B');
  assert.equal(result.issues.length, 2);
  const missing = storageSummary({ jobs: [], resources: [], errors: { project: 'unavailable' } });
  assert.equal(formatStorage(missing.total), '—');
  assert.equal(formatStorage(missing.sections.project), '—');
  assert.equal(formatStorage(missing.sections.shared), '0 B');
  const unavailable = storageSummary({ jobs: [], resources: [], errors: { external: 'unavailable' } });
  assert.equal(formatStorage(unavailable.sections.external), '—');
  assert.equal(formatStorage(unavailable.total), '0 B');
  assert.equal(formatStorage(storageSummary({ jobs: [], resources: [] }).total), '0 B');
  const audio = storageJobs(jobs, 'all', '', 'largest').projects[1];
  assert.equal(audio.incomplete, true);
  assert.equal(audio.batches[0].incomplete, true);
});

test('sort by size or name within each project, batch and job list without mutating the snapshot', () => {
  const tree = sort => storageJobs(jobs, 'all', '', sort).projects;
  const [vision, audio] = tree('largest');
  assert.deepEqual([vision.name, audio.name], ['Vision', 'Audio']);
  assert.equal(vision.bytes, 90);
  assert.deepEqual(vision.batches.map(b => b.name), ['b2', 'b1']);
  assert.deepEqual(vision.batches[1].jobs.map(j => j.name), ['Index', 'Train']);
  assert.equal(tree('smallest')[1].batches[0].jobs[0].name, 'Train');
  assert.equal(tree('name')[0].name, 'Audio');
  assert.equal(jobs[0].name, 'Train');
});

test('archive wins over terminal status, counts precede the status filter and each subtotal respects the query', () => {
  const result = storageJobs(jobs, 'finished', '', 'name');
  assert.deepEqual(result.totals, {
    all: { count: 5, bytes: 175, incomplete: true },
    active: { count: 2, bytes: 100, incomplete: true },
    finished: { count: 2, bytes: 15, incomplete: false },
    archived: { count: 1, bytes: 60, incomplete: false },
  });
  assert.deepEqual(storageJobs(jobs, 'active', 'collect', 'name').totals, result.totals);
  assert.deepEqual(result.projects.map(p => p.bytes), [5, 10]);
  for (const query of [' train ', 'J1', 'b1', 'Vision']) {
    assert.equal(storageJobs(jobs, 'finished', query, 'name').projects.at(-1).bytes, 10);
  }
  assert.equal(storageJobs(jobs, 'archived', '', 'name').projects[0].batches[0].archived, true);
});

test('resource filters isolate each scope and can match project names', () => {
  assert.deepEqual(storageResources(resources, 'shared', '', 'largest'), [resources[2]]);
  assert.deepEqual(storageResources(resources, 'external', 'vision', 'largest'), [resources[3]]);
  assert.deepEqual(storageResources(resources, 'external', '', 'largest'), [resources[4], resources[3]]);
});

test('controller stays available without a node, external scanning is limited to managed nodes', () => {
  assert.deepEqual(scanOptions(), { available: true, external: false });
  assert.deepEqual(scanOptions({ kind: 'direct', status: 'online' }), { available: true, external: false });
  for (const kind of ['ssh', 'local']) {
    assert.deepEqual(scanOptions({ kind, status: 'online' }), { available: true, external: true });
    assert.equal(scanOptions({ kind, status: 'offline' }).available, false);
  }
});

test('project resources group per item and cached row sizes resolve managed and external entries', () => {
  const groups = storageProjectGroups(resources, '', 'largest');
  assert.equal(groups.length, 1);
  assert.equal(groups[0].name, 'Vision');
  assert.equal(groups[0].bytes, 100);
  assert.deepEqual(groups[0].items.map(i => i.name), ['dataset', 'weights.pt']);

  const snap = { node: 'carlaw', scanned_at: 10, external_scanned: true, jobs: [], resources };
  const rootSize = lookupCachedRowSize(snap, { node: 'carlaw', scope: 'project', parts: [] }, { name: 'Vision', managed: { name: 'Vision', is_dir: true, size: 0, mod_time: 1 } });
  assert.equal(rootSize?.bytes, 100);
  assert.equal(rootSize?.externalBytes, 0);
  assert.equal(rootSize?.externalIncomplete, true);

  const itemSize = lookupCachedRowSize(snap, { node: 'carlaw', scope: 'project', parts: ['Vision'] }, { name: 'dataset', managed: { name: 'dataset', is_dir: true, size: 0, mod_time: 1 } });
  assert.deepEqual(itemSize, { bytes: 70, incomplete: false, error: undefined });

  const extSize = lookupCachedRowSize(snap, { node: 'carlaw', scope: 'project', parts: ['Text'] }, { name: 'Inputs', reference: { project: 'Text', name: 'Inputs', path: '/data/inputs', token: 't' } });
  assert.deepEqual(extSize, { bytes: 8000, incomplete: false, error: undefined });
});
