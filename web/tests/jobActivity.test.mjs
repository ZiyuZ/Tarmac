import assert from 'node:assert/strict';
import test from 'node:test';
import { jobActivity } from '../src/components/analytics/activity.ts';

const job = { id: 'j1', execution_id: 'e1', started_at: 100 };
const online = {
  status: 'online',
  last_seen_at: 1000,
  worker_time: 500,
  gpu_sampled_at: 499,
  gpu_snapshot: [
    { assigned_job_id: 'j1', utilization: 90 },
    { assigned_job_id: 'j2', utilization: 5 },
  ],
};
const check = (sample, node = {}, now = 1002) =>
  jobActivity(
    job,
    {
      ...online,
      execution_activity: { e1: { sampled_at: 499, ...sample } },
      ...node,
    },
    true,
    now,
  );

test('clock skew, CPU, logs and reports produce distinct activity signals', () => {
  const a = check({ cpu_at: 497 });
  assert.equal(a.state, 'cpu');
  assert.equal(a.cpu, 5);
  assert.equal(a.heartbeat, 2);
  assert.equal(a.gpu, 90);
  assert.equal(check({ log_at: 499, cpu_at: 497 }).state, 'log');
  assert.equal(check({ log_at: 499, report_at: 499 }).state, 'report');
  assert.equal(check({ stopped: true, cpu_at: 499 }).state, 'stopped');
  assert.equal(check({ blocked_since: 498, cpu_at: 499 }).state, 'cpu');
  assert.equal(check({ blocked_since: 450 }).state, 'blocked');
});

test('missing, stale or unrelated telemetry cannot prove a job is active or suspended', () => {
  assert.equal(check({ stopped: true }, {}, 1016).state, 'stale');
  assert.equal(check({ cpu_at: 499 }, { status: 'offline' }).state, 'offline');
  assert.equal(check({ sampled_at: 470, stopped: true }).state, 'staleSample');
  assert.equal(jobActivity(job, online, false, 1002).state, 'disconnected');
  assert.equal(jobActivity(job, online, true, 1002).state, 'unknown');
  const retry = { execution_activity: { e0: { stopped: true, sampled_at: 499 } } };
  assert.equal(check({}, retry).state, 'unknown');
  assert.equal(check({}, { gpu_probe_error: 'timeout' }).gpu, undefined);
  assert.equal(check({}, { gpu_sampled_at: 451 }).gpu, undefined);
});

test('silence and whole-device utilization are not evidence of a stopped or computing job', () => {
  assert.equal(check({ log_at: 440 }).state, 'idle');
  assert.equal(check({ log_at: 380 }).state, 'quiet');
  assert.equal(check({}).state, 'quiet');
  assert.equal(
    jobActivity({ ...job, progress: { updated_at: 500 } }, online, true, 1002).state,
    'report',
  );
});
