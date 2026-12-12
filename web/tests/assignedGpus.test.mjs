import assert from 'node:assert/strict';
import test from 'node:test';
import { assignedGpuLabel } from '../src/components/analytics/assignedGpus.ts';

const devices = [
  { index: 2, uuid: 'GPU-b', assigned_job_id: 'newer-job' },
  { index: 0, uuid: 'GPU-a' },
  { index: 5, uuid: '' },
];
const label = (ids, snapshot = devices) => assignedGpuLabel(
  { id: 'job', assigned_node: 'worker', assigned_gpus: ids },
  { id: 'worker', gpu_snapshot: snapshot },
);

test('no GPU label for a single-card node, missing inventory or an unassigned job', () => {
  assert.equal(label(['GPU-b'], [devices[0]]), undefined);
  assert.equal(label(['GPU-b'], []), undefined);
  assert.equal(label(['GPU-b'], null), undefined);
  assert.equal(label([]), undefined);
  assert.equal(label(null), undefined);
  const job = { assigned_node: 'worker', assigned_gpus: ['GPU-a'] };
  assert.equal(assignedGpuLabel(job), undefined);
  assert.equal(assignedGpuLabel(job, { id: 'other', gpu_snapshot: devices }), undefined);
});

test('multi-card nodes show physical indices in allocation order, even for a single assigned GPU', () => {
  assert.equal(label(['GPU-b']), 'GPU 2');
  assert.equal(label(['GPU-a', 'GPU-b']), 'GPU 0, 2');
  assert.equal(label(['5', 'GPU-a']), 'GPU 5, 0');
  assert.equal(label(['0']), 'GPU 0');
});

test('unknown or ambiguous devices never produce guessed or partial labels', () => {
  assert.equal(label(['GPU-b', 'GPU-missing']), undefined);
  assert.equal(label(['1']), undefined);
  assert.equal(label(['GPU-b', '2']), undefined);
  assert.equal(label(['GPU-b'], [devices[0], { index: 0, uuid: 'GPU-b' }]), undefined);
  assert.equal(label(['GPU-a'], [devices[1], { index: 0, uuid: 'GPU-c' }]), undefined);
  assert.equal(label(['GPU-a'], [devices[1], { index: -1, uuid: 'GPU-c' }]), undefined);
});
