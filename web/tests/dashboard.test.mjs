import assert from 'node:assert/strict';
import test from 'node:test';
import { applyPriorities, applyProgress, liveSnapshot, upsert } from '../src/dashboard.ts';

test('in-flight dashboard reads replay updates and removals in delivery order', async () => {
  const queue = liveSnapshot();
  const { promise, resolve } = Promise.withResolvers();
  const read = queue.read(promise);
  queue.record(rows => upsert(rows, { id: 'c' }));
  queue.record(rows => rows.filter(row => row.id !== 'a'));
  resolve([{ id: 'a' }, { id: 'b' }]);
  assert.deepEqual(await read, [{ id: 'c' }, { id: 'b' }]);
});

test('only the latest refresh can publish a snapshot or failure', async () => {
  const nodes = liveSnapshot();
  const first = nodes.read(Promise.resolve(['old']));
  const second = nodes.read(Promise.reject(new Error('stale')));
  const third = nodes.read(Promise.resolve(['new']));
  assert.deepEqual(await Promise.all([first, second, third]), [undefined, undefined, ['new']]);
  await assert.rejects(nodes.read(Promise.reject(new Error('offline'))), /offline/);
});

test('stale configuration and progress cannot affect a new attempt', () => {
  const rows = [{ id: 'j', config_revision: 2, execution_id: 'new', status: 'queued' }];
  assert.equal(upsert(rows, { id: 'j', config_revision: 1 }), rows);
  assert.deepEqual(applyProgress(rows, { job_id: 'j', execution_id: 'old', progress: {} }), rows);
  assert.deepEqual(applyPriorities(rows, { j: 3 }), rows);
  assert.equal(applyProgress(rows, { job_id: 'j', execution_id: 'new', progress: 42 })[0].progress, 42);
});
