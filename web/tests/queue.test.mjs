import assert from 'node:assert/strict';
import test from 'node:test';
import { queueWarnings } from '../src/components/analytics/queue.ts';
import { en } from '../src/i18n/en.ts';
import { zh } from '../src/i18n/zh.ts';

const warnings = (reasons, lang = zh, job = {}) =>
  queueWarnings({ status: 'queued', node_req: 'auto', queue_reasons: reasons, ...job }, lang.waiting);

test('ordinary waits need only the queued badge, including when another node is paused', () => {
  assert.equal(zh.status.queued, '等待中');
  for (const code of ['dependency', 'worker', 'workspace', 'gpu_busy', 'external', 'vram']) {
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
  assert.deepEqual(warnings(reasons, zh, { status: 'running' }), []);
  assert.deepEqual(warnings([{ code: 'no_node', detail: 'auto' }]), [zh.waiting.no_node]);
  assert.deepEqual(warnings([{ code: 'no_node', detail: 'gpu' }]), [zh.waiting.no_node + ' · gpu']);
});
