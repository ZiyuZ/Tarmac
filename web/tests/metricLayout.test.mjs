import assert from 'node:assert/strict';
import test from 'node:test';
import {
  metricLayout,
  isMinimizeMetric,
  preferSplit,
} from '../src/components/analytics/metrics.ts';
import { mergeMetricSteps } from '../src/components/analytics/curves.ts';

test('reports at a step merge per phase without discarding unnumbered observations', () => {
  const rows = [
    { id: 1, step: 0, metrics: { loss: 1, examples: 4 } },
    { id: 2, step: 0, phase: 'val', metrics: { loss: 2 } },
    { id: 3, step: 0, phase: 'train', metrics: { loss: 0.4 } },
    { id: 4, metrics: { loss: 0.8 } },
    { id: 5, metrics: { loss: 0.7 } },
  ];
  const merged = mergeMetricSteps(rows);
  assert.equal(merged.length, 4);
  assert.deepEqual(merged[0].metrics, { loss: 0.4, examples: 4 });
  assert.equal(merged[1].metrics.loss, 2);
  assert.equal(rows[0].metrics.loss, 1);
  const layout = metricLayout(merged, 'Epoch', 'Sample');
  assert.equal(layout.axis, 'Sample');
  assert.deepEqual(
    layout.samples.map((r) => r.step),
    [1, 2, 3, 4],
  );
});

test('group by metric prefix, avoid redundant epochs, preserve independent step and epoch', () => {
  const row = {
    step: 2,
    metrics: { epoch: 2, 'train/loss': 0.2, 'val/AP': 0.8, 'val/AUC': 0.9, lr: 0.001 },
  };
  const layout = metricLayout([row], 'Step', 'Sample');
  assert.equal(layout.axis, 'Epoch');
  assert.deepEqual(layout.columns, ['lr', 'train/loss', 'val/AP', 'val/AUC']);
  assert.deepEqual(layout.groups.get('val'), ['val/AP', 'val/AUC']);
  assert.deepEqual(layout.groups.get(''), ['lr']);
  const independent = metricLayout([{ ...row, step: 100 }], 'Epoch', 'Sample');
  assert.equal(independent.axis, 'Step');
  assert.ok(independent.columns.includes('epoch'));
  assert.equal(metricLayout([{ step: 2, metrics: { loss: 1 } }], 'Step', 'Sample').axis, 'Step');
});

test('auto layout isolates different scales and large metric sets', () => {
  const line = (...values) => ({ points: values.map((value) => ({ value })) });
  assert.equal(preferSplit([line(0.4, 0.45), line(100, 150)]), true);
  assert.equal(preferSplit([line(0.4, 0.6), line(0.5, 0.8)]), false);
  assert.equal(preferSplit([line(0.4)]), false);
  assert.equal(preferSplit(Array(6).fill(line(1, 2))), true);
});

test('loss and error columns minimize, scores and rates maximize', () => {
  for (const k of ['train/loss', 'val/RMSE', 'error_rate', 'latency_ms', 'wer']) {
    assert.equal(isMinimizeMetric(k), true, k);
  }
  for (const k of ['val/AP@1s', 'val/AUC', 'accuracy', 'val/mTTA', 'throughput']) {
    assert.equal(isMinimizeMetric(k), false, k);
  }
});
