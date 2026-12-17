import assert from 'node:assert/strict';
import test from 'node:test';
import { formatAge, formatDuration, isOOMOrSigkill } from '../src/utils.ts';
import { jobActivity } from '../src/components/analytics/activity.ts';

const job = { id: 'j1', execution_id: 'e1', started_at: 100 };
const online = {
  status: 'online',
  last_seen_at: 500,
  gpu_sampled_at: 499,
  gpu_snapshot: [
    { assigned_job_id: 'j1', utilization: 90 },
    { assigned_job_id: 'j2', utilization: 5 },
  ],
};
const check = (sample, node = {}, now = 502) =>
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

test('CPU, logs and reports produce distinct activity signals', () => {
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
  assert.equal(check({ stopped: true }, {}, 516).state, 'stale');
  assert.equal(check({ cpu_at: 499 }, { status: 'offline' }).state, 'offline');
  assert.equal(check({ sampled_at: 470, stopped: true }).state, 'staleSample');
  assert.equal(jobActivity(job, online, false, 502).state, 'disconnected');
  assert.equal(jobActivity(job, online, true, 502).state, 'unknown');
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
    jobActivity({ ...job, progress: { updated_at: 500 } }, online, true, 502).state,
    'report',
  );
});

test('fresh reports, logs and CPU cannot hide a lack of forward movement', () => {
  const running = {
    ...job,
    progress: { updated_at: 501, stage: 'train', current: 3, total: 10, advanced_at: 202, percent: 30 },
  };
  const node = {
    ...online,
    execution_activity: { e1: { sampled_at: 500, log_at: 500, cpu_at: 501 } },
  };
  const a = jobActivity(running, node, true, 502);
  assert.equal(a.progress, 300);
  assert.equal(a.report, 1);
  assert.equal(a.state, 'unchanged');
  assert.equal(jobActivity(running, node, true, 501).state, 'report');
  assert.equal(jobActivity(running, node, false, 502).state, 'disconnected');
  assert.equal(jobActivity(running, node, true, 515).state, 'stale');
  assert.equal(jobActivity(running, { ...node, status: 'offline' }, true, 502).state, 'offline');
  node.execution_activity.e1.stopped = true;
  assert.equal(jobActivity(running, node, true, 502).state, 'stopped');
  node.execution_activity.e1 = { sampled_at: 500, blocked_since: 450 };
  assert.equal(jobActivity(running, node, true, 502).state, 'blocked');
});

test('progress warnings adapt to reporting cadence without guessing progress for plain scripts', () => {
  const node = { ...online, last_seen_at: 5000 };
  const activity = progress =>
    jobActivity({ ...job, progress: { updated_at: 5000, ...progress } }, node, true, 5000);
  assert.equal(activity({ label: 'Loading data' }).state, 'report');
  assert.equal(activity({ label: 'Loading data' }).progress, undefined);
  assert.equal(activity({ stage: 'train', current: 2, advanced_at: 4500, interval_sec: 180 }).state, 'report');
  assert.equal(activity({ stage: 'train', current: 2, advanced_at: 4460, interval_sec: 180 }).state, 'unchanged');
  assert.equal(activity({ stage: 'train', current: 2, advanced_at: 4900, interval_sec: 2 }).warnAfter, 300);
  assert.equal(activity({ stage: 'train', current: 2, advanced_at: 4900, interval_sec: 1800 }).warnAfter, 3600);
});

test('a measured slow cadence replaces the generic quiet warning until progress is overdue', () => {
  const node = {
    ...online,
    execution_activity: { e1: { sampled_at: 500, report_at: 260 } },
  };
  const progress = { stage: 'train', current: 2, advanced_at: 260, interval_sec: 180, updated_at: 260 };
  const a = jobActivity({ ...job, progress }, node, true, 502);
  assert.equal(a.state, 'idle');
  assert.equal(a.progress, 242);
  assert.equal(a.warnAfter, 540);
});

test('invalid clock order cannot be displayed as a zero-second job', () => {
  assert.equal(formatDuration(30000, 2000), '—');
  assert.equal(formatDuration(30000, 30000), '0s');
  assert.equal(formatDuration(30000, 30080), '1m 20s');
});

test('recent reports take priority over incidental CPU and log samples for one minute', () => {
  for (const seconds of [0, 3, 15, 59]) {
    const a = check({ report_at: 502 - seconds, cpu_at: 502, log_at: 501 });
    assert.equal(a.state, 'report');
    assert.equal(a.olderReport, undefined);
  }
  const a = check({ report_at: 442, cpu_at: 502 });
  assert.equal(a.state, 'cpu');
  assert.equal(a.olderReport, 60);
  assert.equal(formatAge(a.olderReport, 'zh-CN'), '1 分钟前');
  assert.equal(formatAge(0, 'zh-CN'), '刚刚');
  assert.equal(formatAge(9, 'en'), 'just now');
  assert.equal(formatAge(undefined), '—');
  assert.equal(check({ report_at: 502, stopped: true }).state, 'stopped');
  assert.equal(check({ report_at: 502 }, { last_seen_at: 400 }).state, 'stale');
});

test('failure labels use the actual exit code and exclude manual cancellations', () => {
  assert.equal(isOOMOrSigkill({ status: 'failed', exit_code: 137 }), true);
  assert.equal(isOOMOrSigkill({ status: 'cancelled', exit_code: 137 }), false);
  assert.equal(isOOMOrSigkill({ status: 'failed', exit_code: 1, failure_reason: 'room 137' }), false);
});

test('stage completion removes ETA and counter warnings while job remains running', () => {
  const live = { ...job, status: 'running', progress: {
    stage: 'val', current: 2, total: 10, stage_eta_sec: 64, advanced_at: 500, updated_at: 500,
  } };
  assert.equal(jobActivity(live, online, true, 502).stageEta, 64);
  const fresh = { ...online, last_seen_at: 801 };
  assert.equal(jobActivity(live, fresh, true, 801).state, 'unchanged');
  assert.equal(jobActivity(live, fresh, true, 801).stageEta, undefined);
  live.progress.current = 10;
  assert.equal(jobActivity(live, online, true, 502).stageEta, undefined);
  assert.notEqual(jobActivity(live, fresh, true, 801).state, 'unchanged');
});
