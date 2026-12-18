import assert from 'node:assert/strict';
import test from 'node:test';
import { batchConfig, batchPatch, notifierParts, parseSignedInt } from '../src/batchConfig.ts';

const batch = {
  id: 'test', notify_on: 'every_job', notifier_ref: 'orca:session:one', on_failure: 'continue',
  notify_debounce_sec: 42, project_dir: '/work', priority: 0, archived: false,
};

test('a policy-only patch pins the initial route without resubmitting it as an edit', () => {
  const expected = batchConfig(batch);
  assert.equal(batchPatch(expected, batchConfig({ ...batch, archived: true, paused: true })), undefined);
  const draft = { ...expected, notify_on: 'batch_only' };
  assert.deepEqual(batchPatch(expected, draft), { expected, notify_on: 'batch_only' });
  assert.ok(batchPatch(expected, batchConfig({ ...batch, notifier_ref: 'orca:session:two' })));
});

test('empty batch values clear fields and remain comparable after a read', () => {
  const expected = batchConfig(batch);
  const clear = { notifier_ref: '', project_dir: '', notify_debounce_sec: 0 };
  assert.deepEqual(batchPatch(expected, { ...expected, ...clear }), { expected, ...clear });
  assert.equal(batchPatch({ ...expected, ...clear }, batchConfig({
    ...batch, notifier_ref: undefined, project_dir: undefined, notify_debounce_sec: 0,
  })), undefined);
});

test('recipient parsing keeps nested session IDs intact and detects missing channels', () => {
  const channels = [{ name: 'orca', enabled: true, config: { require_target: true } }];
  assert.deepEqual(notifierParts(batch.notifier_ref, channels), {
    channel: 'orca', target: 'session:one', required: true, unavailable: false,
  });
  assert.equal(notifierParts('paseo:agent', channels).unavailable, true);
  assert.equal(notifierParts('', channels).unavailable, false);
});

test('temporary retention is preserved on unrelated edits and can be explicitly cleared', () => {
  const original = batchConfig({ ...batch, ttl_sec: 3600 });
  assert.equal(original.ttl_sec, 3600);
  const archived = batchConfig({ ...batch, ttl_sec: 3600, archived: true, expires_at: 2000 });
  assert.equal(batchPatch(original, archived), undefined);
  assert.deepEqual(batchPatch(original, batchConfig(batch)), { expected: original, ttl_sec: 0 });
});

test('batch priority supports negative values and only patches when changed', () => {
  const original = batchConfig({ ...batch, priority: -10 });
  assert.equal(original.priority, -10);
  assert.equal(batchPatch(original, batchConfig({ ...batch, priority: -10 })), undefined);
  assert.deepEqual(batchPatch(original, { ...original, priority: 0 }), { expected: original, priority: 0 });
  assert.deepEqual(batchPatch(batchConfig(batch), { ...batchConfig(batch), priority: -20 }), {
    expected: batchConfig(batch), priority: -20,
  });
});

test('parseSignedInt accepts negative, zero and positive integers and rejects partial input', () => {
  assert.equal(parseSignedInt('-10'), -10);
  assert.equal(parseSignedInt(' -1 '), -1);
  assert.equal(parseSignedInt('0'), 0);
  assert.equal(parseSignedInt('+5'), 5);
  assert.equal(parseSignedInt(''), undefined);
  assert.equal(parseSignedInt('-'), undefined);
  assert.equal(parseSignedInt('1.5'), undefined);
  assert.equal(parseSignedInt('abc'), undefined);
});
