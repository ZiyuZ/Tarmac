import assert from 'node:assert/strict';
import test from 'node:test';
import { buildStorageTreemap, resolveTreemapPath, squarify } from '../src/treemap.ts';

const labels = {
  managed: 'Managed',
  controller: 'Controller',
  outputs: 'Job Outputs',
  resources: 'Resources',
  project: 'Project Resources',
  shared: 'Shared Resources',
  external: 'External References',
  logs: 'Logs',
  artifacts: 'Artifacts',
  unnamed: 'Unnamed',
  other: (n) => `Other (${n})`,
};

test('squarify fills bounds without overlap and preserves area proportions', () => {
  const items = [
    { id: 'a', v: 60 },
    { id: 'b', v: 30 },
    { id: 'c', v: 10 },
    { id: 'zero', v: 0 },
  ];
  const bounds = { x: 0, y: 0, width: 400, height: 200 };
  const rects = squarify(items, (i) => i.v, bounds);
  assert.equal(rects.length, 3);
  const totalArea = rects.reduce((s, r) => s + r.width * r.height, 0);
  assert.ok(Math.abs(totalArea - 80000) < 1e-6);
  for (const r of rects) {
    assert.ok(r.x >= -1e-6 && r.y >= -1e-6);
    assert.ok(r.x + r.width <= 400 + 1e-6 && r.y + r.height <= 200 + 1e-6);
    assert.ok(r.width > 0 && r.height > 0);
  }
  const byId = Object.fromEntries(rects.map((r) => [r.item.id, r.width * r.height]));
  assert.ok(Math.abs(byId.a / totalArea - 0.6) < 1e-6);
  assert.ok(Math.abs(byId.b / totalArea - 0.3) < 1e-6);
  assert.ok(Math.abs(byId.c / totalArea - 0.1) < 1e-6);
});

test('buildStorageTreemap separates outputs from per-item project and shared resources', () => {
  const snap = {
    node: 'carlaw',
    scanned_at: 100,
    external_scanned: true,
    jobs: [
      { job_id: 'j1', batch_id: 'b1', name: 'dora', project: 'exp', status: 'succeeded', archived: false, bytes: 500 },
    ],
    resources: [
      { scope: 'project', project: 'exp', name: 'dora_cache', is_dir: true, bytes: 300 },
      { scope: 'project', project: 'exp', name: 'gaze_cache', is_dir: true, bytes: 150 },
      { scope: 'shared', project: '', name: 'hf', is_dir: true, bytes: 50 },
      { scope: 'external', project: 'exp', name: 'raw', is_dir: true, bytes: 9999 },
    ],
  };

  const managed = buildStorageTreemap(snap, 'managed', labels);
  assert.equal(managed.bytes, 1000);
  assert.deepEqual(managed.children?.map((c) => c.id), ['outputs', 'res/project', 'res/shared']);
  const projBranch = managed.children[1];
  assert.equal(projBranch.children?.[0].label, 'exp');
  assert.deepEqual(projBranch.children?.[0].children?.map((c) => c.label), ['dora_cache', 'gaze_cache']);

  const trail = resolveTreemapPath(managed, ['res/project', 'res/project/exp']);
  assert.equal(trail.length, 3);
  assert.equal(trail[2].label, 'exp');

  const ext = buildStorageTreemap(snap, 'external', labels);
  assert.equal(ext.bytes, 9999);
  assert.equal(ext.children?.[0].label, 'raw');
});

test('buildStorageTreemap splits controller storage into logs and artifacts', () => {
  const snap = {
    node: '',
    scanned_at: 100,
    external_scanned: false,
    jobs: [
      { job_id: 'j1', batch_id: 'b1', name: 'run', project: 'exp', status: 'succeeded', archived: false, bytes: 120, logs_bytes: 40, artifacts_bytes: 80 },
    ],
    resources: [],
  };
  const root = buildStorageTreemap(snap, 'managed', labels);
  assert.equal(root.bytes, 120);
  assert.deepEqual(root.children?.map((c) => c.id), ['ctrl/logs', 'ctrl/artifacts']);
});
