import assert from 'node:assert/strict';
import test from 'node:test';
import { csvRow } from '../src/components/analytics/csv.ts';
import { curvePoints } from '../src/components/analytics/curves.ts';
import { formatEpoch, formatMetric, formatProgressLabel } from '../src/utils.ts';

test('fractional epochs use whole percentages and carry at epoch boundaries', () => {
  assert.deepEqual(
    [0, 0.25007303534910896, 0.49998, 0.99998, 1, 1.005, 1.7502, 3.04].map(formatEpoch),
    ['0', '0+25%', '0+50%', '1', '1', '1+1%', '1+75%', '3+4%'],
  );
  assert.equal(formatMetric(1.250073, 6, 'best_epoch'), '1+25%');
  assert.equal(formatMetric(1.250073, 6, 'loss'), '1.250073');
});

test('progress labels change only explicit decimal epoch counters', () => {
  assert.equal(formatProgressLabel('Epoch 0.25/4 · Validation'), 'Epoch 0+25%/4 · Validation');
  assert.equal(formatProgressLabel('Train epoch 1.501 · loss=0.25'), 'Train epoch 1+50% · loss=0.25');
  for (const text of [undefined, 'Epoch 1+25%', 'Step 0.25', 'epoch 0.25%', 'epoch 1.2.3']) {
    assert.equal(formatProgressLabel(text), text);
  }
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
