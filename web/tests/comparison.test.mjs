import { curveAxis } from '../src/components/analytics/metrics.ts';
import assert from 'node:assert/strict';
import test from 'node:test';
import {
  comparisonColumns,
  comparisonCsv,
  configColumns,
  sampleTitle,
} from '../src/components/analytics/comparison.ts';
import { curvePoints } from '../src/components/analytics/curves.ts';

test('winners are scoped to their metric and phase, keeping raw precision and coordinates', () => {
  const rows = [
    {
      status: 'succeeded',
      phase_metrics: {
        val: { loss: { value: 0.5 }, epoch: { value: 1 }, lr: { value: 0.0001 } },
        train: { loss: { value: 0.01 } },
        test: { AP: { value: 0.843821 } },
        summary: { AP: { value: 0.99 } },
      },
    },
    {
      status: 'succeeded',
      phase_metrics: {
        train: { loss: { value: 0.1 } },
        val: { loss: { value: 0.3, epoch: 3, step: 42 } },
        test: { AP: { value: 0.843834 } },
      },
    },
  ];
  const latest = comparisonColumns({ rows }, 'latest');
  assert.deepEqual(
    latest.map((c) => [c.name, c.best]),
    [
      ['train/loss', 0.01],
      ['val/loss', 0.3],
      ['val/lr', undefined],
    ],
  );
  assert.equal(sampleTitle(latest[1].sample(rows[1])), 'Epoch 3 · Step 42 · 0.3');
  assert.equal(sampleTitle({ epoch: 1.25007, step: 50, value: 0.3 }), 'Epoch 1+25% · Step 50 · 0.3');
  const final = comparisonColumns({ rows }, 'test');
  assert.deepEqual(
    final.map((c) => [c.name, c.best]),
    [
      ['summary/AP', 0.99],
      ['test/AP', 0.843834],
    ],
  );
  assert.equal(final[0].sample(rows[1]), undefined);
});

test('compare only the selected phase, fall back to report order after step resets', () => {
  const reports = [
    [1, 1, 4],
    [1, 2, 3],
    [2, 1, 2],
  ].map(([epoch, step, loss]) => ({
    phase: 'train',
    step,
    metrics: { epoch, loss },
  }));
  reports.push({ phase: 'val', metrics: { epoch: 2, loss: 100 } });
  const points = curvePoints('a', 'job', reports, 'loss', 'train');
  assert.deepEqual(
    points.map((p) => p.value),
    [4, 3, 2],
  );
  assert.equal(curveAxis(points), 'sample');
  assert.equal(curveAxis(points.slice(0, 2)), 'step');
  assert.equal(curveAxis([points[0], points[2]]), 'epoch');
  assert.equal(curveAxis(curvePoints('a', 'job', reports, 'loss', 'val')), 'epoch');
});

test('a job without reports has no metric columns', () => {
  const summary = { rows: [{ phase_metrics: {} }] };
  assert.deepEqual(comparisonColumns(summary, 'latest'), []);
});

test('each named phase in the training view can also be compared across runs', () => {
  const sample = { value: 0.5, epoch: 1 };
  const rows = [{ phase_metrics: { warmup: { loss: sample }, summary: { loss: sample } } }];
  assert.deepEqual(
    comparisonColumns({ rows }, 'latest').map((c) => c.name),
    ['warmup/loss'],
  );
  assert.equal(
    curvePoints('a', 'warmup', [{ phase: 'warmup', metrics: { loss: 0.5 } }], 'loss', 'warmup')
      .length,
    1,
  );
});

test('exclude failed runs from ranking and put differing fields first', () => {
  const rows = [
    {
      status: 'failed',
      config: { a: { x: 1, y: [0] }, b: null },
      phase_metrics: { val: { loss: { value: 0.1 } } },
    },
    {
      status: 'succeeded',
      config: { a: { y: [0], x: 1 } },
      phase_metrics: { val: { loss: { value: 0.2 } } },
    },
  ];
  assert.equal(comparisonColumns({ rows }, 'latest')[0].best, 0.2);
  const cols = configColumns(rows);
  assert.deepEqual(
    cols.map((c) => c.name),
    ['config.b', 'config.a'],
  );
  assert.equal(cols[0].value(rows[0]), 'null');
  assert.equal(cols[0].value(rows[1]), undefined);
});

test('comparison CSV follows the table orientation and job order without rounding or filling gaps', () => {
  const rows = [
    { job_id: 'b', job_name: 'B', node: 'n', status: 'succeeded', phase_metrics: { val: { loss: { value: 0.12345678 } } } },
    { job_id: 'a', job_name: 'A', status: 'failed', phase_metrics: {}, config: { seed: 42 } },
  ];
  const metrics = comparisonColumns({ rows }, 'latest');
  assert.deepEqual(comparisonCsv(rows, metrics, true), [
    ['job_id', 'b', 'a'],
    ['job_name', 'B', 'A'],
    ['status', 'succeeded', 'failed'],
    ['node', 'n', undefined],
    ['val/loss', 0.12345678, undefined],
  ]);
  assert.deepEqual(comparisonCsv(rows, metrics, false)[1], ['b', 'B', 'succeeded', 'n', 0.12345678]);
  assert.deepEqual(comparisonCsv(rows, configColumns(rows), true).at(-1), ['config.seed', undefined, '42']);
});
