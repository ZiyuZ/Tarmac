import assert from 'node:assert/strict';
import test from 'node:test';
import {
  metricLayout,
  metricGoal,
  preferSplit,
  trainingView,
  bestObservation,
  metricGroups,
} from '../src/components/analytics/metrics.ts';
import { mergeMetricSteps } from '../src/components/analytics/curves.ts';
import { computeEMA } from '../src/utils.ts';

test('merge numbered reports per phase, keep unnumbered reports and original coordinates', () => {
  const rows = [
    { id: 1, phase: 'train', step: 0, metrics: { loss: 1, examples: 4 } },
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
  const layout = metricLayout(merged, 'Sample');
  assert.equal(layout.axis, 'Sample');
  assert.deepEqual(
    layout.samples.map((r) => r.x),
    [1, 2, 3, 4],
  );
  assert.equal(layout.samples[0].step, 0);
});

test('one measurement per epoch has one axis, without synthetic counter series', () => {
  const rows = mergeMetricSteps([
    { phase: 'train', metrics: { epoch: 1, loss: 0.6 } },
    { phase: 'train', metrics: { epoch: 1, lr: 0.001 } },
    { phase: 'train', metrics: { epoch: 2, loss: 0.3 } },
  ]);
  assert.equal(rows.length, 2);
  const layout = metricLayout(rows, 'Sample');
  assert.equal(layout.axis, 'Epoch');
  assert.deepEqual(
    trainingView(rows, 'Sample').columns.map((c) => c.name),
    ['loss', 'lr'],
  );
  assert.equal(
    metricLayout([{ step: 200, metrics: { epoch: 2, loss: 1 } }], 'Sample').axis,
    'Epoch',
  );
  assert.equal(metricLayout([{ step: 200, metrics: { loss: 1 } }], 'Sample').axis, 'Step');
});

test('rounded epoch labels preserve distinct samples, alignment, and numeric ordering', () => {
  const rows = [
    { phase: 'train', metrics: { epoch: 0.2499, loss: 0.6 } },
    { phase: 'train', metrics: { epoch: 0.2501, loss: 0.4 } },
    { phase: 'val', metrics: { epoch: 0.2501, loss: 0.5 } },
  ];
  const { formatX, observations } = trainingView(rows, 'Sample');
  assert.deepEqual(observations.map((r) => r.x), [0.2499, 0.2501]);
  assert.deepEqual(observations.map((r) => formatX(r.x)), ['0+25%', '0+25%']);
  assert.equal(observations[1].values.size, 2);
  const steps = trainingView([1, 2].map((step) => ({ ...rows[0], step })), 'Sample');
  assert.equal(steps.axis, 'Step');
  assert.equal(steps.formatX(2), '2');
  assert.equal(steps.observations[0].detail, 'Epoch 0+25%');
});

test('across resets use observation order for latest and smoothing, or an explicit global step', () => {
  const reports = [
    [1, 1, 4],
    [1, 2, 3],
    [2, 1, 2],
  ].map(([epoch, step, loss]) => ({ step, metrics: { epoch, loss } }));
  const view = trainingView(mergeMetricSteps(reports), 'Sample');
  assert.equal(view.axis, 'Sample');
  const losses = view.observations.map((row) => row.values.get(view.columns[0].id));
  assert.deepEqual(losses, [4, 3, 2]);
  assert.equal(view.observations.at(-1).detail, 'Epoch 2 · Step 1');
  assert.equal(computeEMA(losses, 0.6).at(-1), 2.96);
  const global = trainingView(
    reports.map((r, i) => ({ ...r, step: 10 + i })),
    'Sample',
  );
  assert.equal(global.axis, 'Step');
  assert.deepEqual(
    global.observations.map((r) => r.x),
    [10, 11, 12],
  );
});

test('align shared epochs without mixing phases or ranking counters', () => {
  const view = trainingView(
    mergeMetricSteps([
      { phase: 'val', metrics: { epoch: 1, loss: 0.5 } },
      { phase: 'train', metrics: { epoch: 1, loss: 0.01 } },
      { phase: 'train', metrics: { epoch: 2, loss: 0.02 } },
      { phase: 'val', metrics: { epoch: 2, loss: 0.3 } },
    ]),
    'Sample',
  );
  const { columns, observations } = view;
  assert.equal(view.axis, 'Epoch');
  assert.equal(observations.length, 2);
  assert.deepEqual(
    columns.map((c) => c.name),
    ['train/loss', 'val/loss'],
  );
  assert.deepEqual(
    columns.map((c) => bestObservation(observations, c.id, c.goal).x),
    [1, 2],
  );
  assert.equal(bestObservation(observations, columns[0].id, null), undefined);
  assert.equal(bestObservation(observations, columns[0].id, 'max').x, 2);
});

test('prefix and metric-family filters can coexist', () => {
  const { columns } = trainingView(
    [
      {
        phase: 'train',
        metrics: { 'train/loss': 0.1, 'val/AP': 0.8, 'val/AP@1s': 0.9, 'val/AUC': 0.91, lr: 0.001 },
      },
    ],
    'Sample',
  );
  const groups = metricGroups(columns);
  assert.equal(groups.get('val').length, 3);
  assert.equal(groups.get('AP').length, 2);
  assert.equal(groups.get('').length, 1);
});

test('auto layout isolates different scales and large metric sets', () => {
  const line = (...values) => ({ points: values.map((value) => ({ value })) });
  assert.equal(preferSplit([line(0.4, 0.45), line(100, 150)]), true);
  assert.equal(preferSplit([line(0.4, 0.6), line(0.5, 0.8)]), false);
  assert.equal(preferSplit([line(0.4)]), false);
  assert.equal(preferSplit(Array(6).fill(line(1, 2))), true);
});

test('only recognized objectives get an automatic ranking direction', () => {
  for (const k of ['train/loss', 'val/RMSE', 'error_rate', 'latency_ms', 'wer'])
    assert.equal(metricGoal(k), 'min', k);
  for (const k of ['val/AP@1s', 'val/AUC', 'accuracy', 'throughput'])
    assert.equal(metricGoal(k), 'max', k);
  for (const k of ['seed', 'lr', 'epoch', 'samples', 'unknown'])
    assert.equal(metricGoal(k), null, k);
});
