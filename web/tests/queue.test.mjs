import assert from 'node:assert/strict';
import test from 'node:test';
import { batchQueueActions, queueOrder, queueWarnings } from '../src/components/analytics/queue.ts';
import { canRestartJob } from '../src/utils.ts';
import { en } from '../src/i18n/en.ts';
import { zh } from '../src/i18n/zh.ts';

const warnings = (reasons, lang = zh, job = {}) =>
  queueWarnings({ status: 'queued', node_req: 'auto', queue_reasons: reasons, ...job }, lang.waiting);

test('ordinary waits need only the queued badge, including when another node is paused', () => {
  assert.equal(zh.status.queued, '等待中');
  for (const code of ['batch_paused', 'dependency', 'worker', 'workspace', 'gpu_busy', 'external', 'vram']) {
    assert.deepEqual(warnings([{ code }]), []);
    assert.deepEqual(warnings([{ node: 'local', code: 'paused' }, { node: 'gpu', code }]), []);
  }
});

test('actionable constraints are localized and retain scheduler order', () => {
  const codes = [
    'no_node', 'tags', 'disabled', 'paused', 'offline', 'gpu_probe',
    'vram_capacity', 'gpu_count', 'vram_limit', 'disk',
  ];
  for (const lang of [zh, en]) {
    const messages = warnings(codes.map(code => ({ code })), lang);
    assert.equal(messages.length, codes.length);
    assert.deepEqual(messages, codes.map(code => lang.waiting[code]));
  }
});

test('avoid duplicate node names and stale warnings while preserving capacity details', () => {
  const reasons = [{ node: 'gpu', code: 'vram_limit', detail: '2 × 8192 MiB' }];
  assert.deepEqual(warnings(reasons), [zh.waiting.vram_limit + ' · gpu · 2 × 8192 MiB']);
  assert.deepEqual(warnings(reasons, zh, { assigned_node: 'gpu' }), [zh.waiting.vram_limit + ' · 2 × 8192 MiB']);
  assert.deepEqual(warnings(reasons, zh, { node_req: 'gpu' }), [zh.waiting.vram_limit + ' · 2 × 8192 MiB']);
  assert.deepEqual(warnings(reasons, zh, { status: 'running' }), []);
  assert.deepEqual(warnings([{ code: 'no_node', detail: 'auto' }]), [zh.waiting.no_node]);
  assert.deepEqual(warnings([{ code: 'no_node', detail: 'gpu' }]), [zh.waiting.no_node + ' · gpu']);
});

test('queue positions follow controller order across batches after in-place priority updates', () => {
  const jobs = ['A2', 'A1', 'B1', 'C1'].map((id) => ({
    id, batch_id: id[0], status: 'queued', priority: 0, created_at: id === 'B1' ? 10 : 20,
  }));
  const before = queueOrder(jobs);
  assert.deepEqual([...before.positions], [['B1', 1], ['A1', 2], ['A2', 3], ['C1', 4]]);
  assert.equal(before.firstByBatch.get('A'), 2);
  assert.ok(before.batchRank('B') < before.batchRank('A'));

  jobs[0].priority = 10;
  const after = queueOrder(jobs);
  assert.deepEqual([...after.positions], [['A2', 1], ['B1', 2], ['A1', 3], ['C1', 4]]);
  assert.deepEqual(after.jobsByBatch.get('A').map(j => j.id), ['A2', 'A1']);
  assert.ok(after.batchRank('A') < after.batchRank('B'));
  assert.deepEqual(jobs.map(j => j.id), ['A2', 'A1', 'B1', 'C1']);
});

test('dispatched and finished jobs stay outside the controller queue', () => {
  const { positions, firstByBatch, jobsByBatch, batchRank } = queueOrder([
    { id: 'done', batch_id: 'A', status: 'succeeded' },
    { id: 'waiting', batch_id: 'A', status: 'queued', execution_id: '' },
    { id: 'running', batch_id: 'A', status: 'running' },
    { id: 'worker', batch_id: 'B', status: 'queued', execution_id: 'worker-q' },
    { id: 'failed', batch_id: 'C', status: 'failed' },
  ]);
  assert.deepEqual([...positions], [['waiting', 1]]);
  assert.deepEqual([...firstByBatch], [['A', 1]]);
  assert.deepEqual(jobsByBatch.get('A').map(j => j.id), ['running', 'waiting', 'done']);
  assert.ok(batchRank('A') < batchRank('C'));
  assert.ok(batchRank('B') < batchRank('C'));
});

test('batch pause and resume are independent of reordering and do not prevent archiving', () => {
  const actions = (batch, busy, ids = []) => batchQueueActions(
    { id: 'A', ...batch }, busy, new Map(ids.map((id, i) => [id, i + 1])),
  );
  const schedulable = { canAppend: true, canSchedule: true, canMove: false, canArchive: false };
  assert.deepEqual(actions({}, true), schedulable); // only running jobs
  assert.deepEqual(actions({}, true, ['A']), schedulable);
  assert.deepEqual(actions({ paused: true }, true, ['A', 'B']), { ...schedulable, canMove: true });
  assert.deepEqual(actions({ paused: true }, false), { ...schedulable, canArchive: true });
  assert.deepEqual(actions({}, false), { canAppend: true, canSchedule: false, canMove: false, canArchive: true });
  for (const flags of [{ archived: true }, { purge_pending: true }]) {
    assert.deepEqual(actions({ paused: true, ...flags }, false), {
      canAppend: false, canSchedule: false, canMove: false, canArchive: false,
    });
  }
});

test('queue positions isolate distinct pinned nodes while counting auto competitors ahead', () => {
  const jobs = [
    { id: 'c1', batch_id: 'B1', status: 'queued', priority: 0, created_at: 1, node_req: 'carlaw' },
    { id: 'c2', batch_id: 'B1', status: 'queued', priority: 0, created_at: 2, node_req: 'carlaw' },
    { id: 'l1', batch_id: 'B2', status: 'queued', priority: 0, created_at: 3, node_req: 'local' },
    { id: 'c3', batch_id: 'B1', status: 'queued', priority: 0, created_at: 4, node_req: 'carlaw' },
    { id: 'l2', batch_id: 'B2', status: 'queued', priority: 0, created_at: 5, node_req: 'local' },
  ];
  assert.deepEqual(
    [...queueOrder(jobs).positions],
    [['c1', 1], ['c2', 2], ['l1', 1], ['c3', 3], ['l2', 2]],
  );

  const mixed = [
    { id: 'a1', batch_id: 'B0', status: 'queued', priority: 0, created_at: 1, node_req: 'auto' },
    { id: 'c1', batch_id: 'B1', status: 'queued', priority: 0, created_at: 2, node_req: 'carlaw' },
    { id: 'l1', batch_id: 'B2', status: 'queued', priority: 0, created_at: 3, node_req: 'local' },
    { id: 'c2', batch_id: 'B1', status: 'queued', priority: 0, created_at: 4, node_req: 'carlaw' },
    { id: 'a2', batch_id: 'B0', status: 'queued', priority: 0, created_at: 5, node_req: 'auto' },
  ];
  assert.deepEqual(
    [...queueOrder(mixed).positions],
    [['a1', 1], ['c1', 2], ['l1', 2], ['c2', 3], ['a2', 5]],
  );
});

test('paused batches keep global ordering for moves without inflating active wait positions', () => {
  const jobs = ['A1', 'B1', 'A2'].map((id, i) => ({
    id, batch_id: id[0], status: 'queued', priority: 0, created_at: i,
    node_req: 'carlaw',
    queue_reasons: id[0] === 'A' ? [{ code: 'batch_paused' }] : [],
  }));
  const ordered = queueOrder(jobs, [{ id: 'A', paused: true }, { id: 'B', paused: false }]);
  assert.deepEqual([...ordered.positions], [['B1', 1]]);
  assert.deepEqual([...ordered.firstByBatch], [['A', 1], ['B', 2]]);
  assert.deepEqual(warnings([...jobs[0].queue_reasons, { code: 'offline' }]), []);
});

test('restarting jobs stay ahead of queued work without occupying wait ranks', () => {
  const jobs = [
    { id: 'q1', batch_id: 'B1', status: 'queued', priority: 10, created_at: 1, node_req: 'auto' },
    { id: 'r1', batch_id: 'B1', status: 'queued', priority: -10, created_at: 2, node_req: 'auto', restarting: true },
    { id: 'q2', batch_id: 'B1', status: 'queued', priority: 0, created_at: 3, node_req: 'auto' },
  ];
  const ordered = queueOrder(jobs);
  assert.deepEqual([...ordered.positions], [['q1', 1], ['q2', 2]]);
  assert.deepEqual(ordered.jobsByBatch.get('B1').map((j) => j.id), ['r1', 'q1', 'q2']);
  assert.equal(canRestartJob({ status: 'running' }), true);
  assert.equal(canRestartJob({ status: 'syncing' }), true);
  assert.equal(canRestartJob({ status: 'queued', execution_id: 'e1' }), true);
  assert.equal(canRestartJob({ status: 'queued' }), false);
  assert.equal(canRestartJob({ status: 'failed' }), false);
});
