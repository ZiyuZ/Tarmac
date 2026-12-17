import assert from 'node:assert/strict';
import test from 'node:test';
import { csvRow } from '../src/components/analytics/csv.ts';
import { curvePoints } from '../src/components/analytics/curves.ts';
import { formatEtaDuration, formatFinishTime, stageEta, stageView } from '../src/stageProgress.ts';
import { formatEpoch, formatMetric } from '../src/utils.ts';

test('fractional epochs use whole percentages and carry at epoch boundaries', () => {
  assert.deepEqual(
    [0, 0.25007303534910896, 0.49998, 0.99998, 1, 1.005, 1.7502, 3.04].map(formatEpoch),
    ['0', '0+25%', '0+50%', '1', '1', '1+1%', '1+75%', '3+4%'],
  );
  assert.equal(formatMetric(1.250073, 6, 'best_epoch'), '1+25%');
  assert.equal(formatMetric(1.250073, 6, 'loss'), '1.250073');
});

test('stage names display verbatim and only the stage counter determines progress', () => {
  const sample = { stage: 'Epoch 4/10', current: 1, total: 4, percent: 25 };
  assert.equal(stageView(sample).title, 'Epoch 4/10');
  assert.equal(stageView(sample).percent, 25);
  assert.equal(stageView({ ...sample, current: 0, percent: 0 }).percent, 0);
  assert.equal(stageView({ ...sample, percent: 99.9999 }).percent, 99.9);
  assert.equal(stageView({ ...sample, current: 4, percent: 100 }).percent, 100);
  const task = stageView({ stage: 'extract', current: 5, total: 20, percent: 25 });
  assert.equal(task.title, 'extract');
  assert.equal(task.percent, 25);
  assert.equal(task.count, '5/20');
  assert.equal(stageView({ stage: 'extract', current: 5 }).description, 'extract 5');
  assert.equal(stageView({ stage: 'extract', current: 5 }).percent, undefined);
  assert.equal(stageView({ updated_at: 123 }), undefined);
});

test('stage ETA counts down live, formats finish times, and hides when stalled or overdue', () => {
  assert.equal(formatEtaDuration(42), '42s');
  assert.equal(formatEtaDuration(125), '2m 5s');
  assert.equal(formatEtaDuration(180), '3m');
  assert.equal(formatEtaDuration(750), '13m');
  assert.equal(formatEtaDuration(5400), '1h 30m');
  assert.equal(formatEtaDuration(93600), '1d 2h');

  const wallNow = new Date(2026, 11, 18, 23, 50, 0).getTime();
  assert.equal(formatFinishTime(wallNow + 5 * 60 * 1000, wallNow), '23:55');
  assert.equal(formatFinishTime(wallNow + 30 * 60 * 1000, wallNow), '12/19 00:20');

  const sample = { stage: 'Epoch 4/10', current: 4, total: 10, stage_eta_sec: 120, advanced_at: 1000 };
  const live = stageEta(sample, 1020, true, wallNow);
  assert.equal(live?.remainingSec, 100);
  assert.equal(live?.duration, '1m 40s');
  assert.equal(live?.finishAt, '23:51');

  assert.equal(stageEta(sample, 1120, true, wallNow), undefined); // overdue
  assert.equal(stageEta(sample, 1300, true, wallNow), undefined); // stalled (>= 300s)
  assert.equal(stageEta(sample, 1020, false, wallNow), undefined); // disconnected
  assert.equal(stageEta({ ...sample, current: 10 }, 1020, true, wallNow), undefined); // complete
});

test('integer metrics have no decimal suffix at any precision', () => {
  for (const decimals of [1, 4, 6]) {
    assert.equal(formatMetric(0, decimals), '0');
    assert.equal(formatMetric(-17, decimals), '-17');
    assert.equal(formatMetric(Number.MAX_SAFE_INTEGER, decimals), '9007199254740991');
  }
});

test('fractional metrics default to four decimal places and follow the setting', () => {
  assert.equal(formatMetric(0.5), '0.5000');
  assert.equal(formatMetric(0.12345678, 1), '0.1');
  assert.equal(formatMetric(0.12345678, 6), '0.123457');
});

test('small learning rates remain visible at low precision', () => {
  assert.equal(formatMetric(1e-7), '1e-7');
  assert.equal(formatMetric(1.234567e-8, 3), '1.235e-8');
  assert.equal(formatMetric(1e-4, 4), '0.0001');
  assert.equal(formatMetric(1e-6, 6), '0.000001');
});

test('curves and CSV retain the original precision when display values are rounded', () => {
  const entries = [{ step: 7, metrics: { loss: 0.1234567890123456 } }];
  const [point] = curvePoints('job', 'run', entries, 'loss');
  assert.equal(formatMetric(point.value, 2), '0.12');
  assert.equal(csvRow([point.step, point.value]), '7,0.1234567890123456');
});
