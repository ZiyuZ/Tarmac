import assert from 'node:assert/strict';
import test from 'node:test';
import { ControllerClock } from '../src/clock.ts';
import { jobActivity } from '../src/components/analytics/activity.ts';

test('the selected time range uses controller time, independent of browser wall time', () => {
  const clock = new ControllerClock();
  const server = 1797078238;
  assert.equal(clock.now(0), undefined);
  clock.observe(String(server * 1000), 100);
  const now = clock.now(1110);
  assert.equal(now, server + 1);
  const latest = server - 15;
  for (const hours of [1, 6, 24]) {
    assert.ok(now - hours * 3600 <= latest && latest <= now);
  }
  const state = jobActivity(
    { execution_id: 'e', progress: { advanced_at: server - 350 } },
    { status: 'online', last_seen_at: server - 1 },
    true,
    now,
  );
  assert.equal(state.heartbeat, 2);
  assert.equal(state.progress, 351);
  assert.equal(state.state, 'unchanged');
});

test('only a valid controller timestamp can establish or replace the clock', () => {
  const clock = new ControllerClock();
  for (const value of [null, '', 'unknown', '0', '-1']) clock.observe(value, 0);
  assert.equal(clock.now(1500), undefined);
  clock.observe('100000', 1500);
  assert.equal(clock.now(2499), 100);
  clock.observe('7200000', 2500);
  assert.equal(clock.now(3500), 7201);
});
