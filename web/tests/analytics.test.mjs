import assert from 'node:assert/strict';
import test from 'node:test';
import { aggregateUsage, summarizeCluster } from '../src/components/analytics/cluster.ts';
import { curvePoints } from '../src/components/analytics/curves.ts';
import { csvRow } from '../src/components/analytics/csv.ts';

test('GPU totals exclude stale offline devices and availability excludes paused nodes', () => {
  const gpu = { utilization: 20, memory_used_mb: 128, memory_total_mb: 1024 };
  const local = { status: 'online', enabled: true, gpu_snapshot: [gpu] };
  const result = summarizeCluster([
    {
      ...local,
      gpu_snapshot: [gpu, { ...gpu, assigned_job_id: 'abc' }, { ...gpu, external_busy: true }],
    },
    { ...local, enabled: false },
    { ...local, paused: true },
    { ...local, status: 'offline' },
  ]);
  assert.deepEqual(result, {
    online: 3,
    total: 5,
    available: 1,
    assigned: 1,
    external: 1,
    utilization: 20,
    used: 640,
    capacity: 5120,
  });
  assert.equal(summarizeCluster([]).utilization, null);
});

test('cluster trends deduplicate node samples by time and exclude CPU-only nodes from GPU averages', () => {
  const point = {
    node_id: 'one',
    cpu_percent: 30,
    mem_used_mb: 50,
    mem_total_mb: 100,
    gpu_util_avg: 60,
    vram_used_mb: 20,
    vram_total_mb: 80,
    created_at: 40,
  };
  const [first, second] = aggregateUsage(
    [
      { ...point, created_at: 65 },
      point,
      { ...point, created_at: 35, gpu_util_avg: 10 },
      {
        ...point,
        node_id: 'two',
        created_at: 41,
        cpu_percent: 80,
        mem_total_mb: 300,
        gpu_util_avg: 0,
        vram_used_mb: 0,
        vram_total_mb: 0,
      },
    ],
    1,
  );
  assert.equal(first.created_at, 41);
  assert.equal(first.gpu_util_avg, 60);
  assert.equal(first.cpu_percent, 55);
  assert.equal(first.mem_used_mb / first.mem_total_mb, 0.25);
  assert.equal(second.cpu_percent, 30);
});

test('cluster time ranges use 30, 120 and 300 second sampling windows', () => {
  const points = [0, 29, 30, 119, 120, 299, 300].map(created_at => ({
    node_id: 'one', created_at, cpu_percent: 30, mem_used_mb: 0, mem_total_mb: 0,
    gpu_util_avg: 0, vram_used_mb: 0, vram_total_mb: 0,
  }));
  const times = hours => aggregateUsage(points, hours).map(point => point.created_at);
  assert.deepEqual(times(1), [29, 30, 119, 120, 299, 300]);
  assert.deepEqual(times(6), [119, 120, 300]);
  assert.deepEqual(times(24), [299, 300]);
});

test('identify unusual values per phase without including test results or messages', () => {
  const entries = [1, 2, 1, 2, 9].map((loss, step) => ({ phase:'train', step, metrics: { loss } }));
  const points = curvePoints(
    'a',
    'run',
    [
      ...entries,
      ...[9, 9, 9, 9, 1].map((loss) => ({ phase: 'val', metrics: { loss } })),
      { phase: 'summary', metrics: { loss: 900 } },
      { phase: 'test', metrics: { loss: 100 } },
      { message: 'done' },
    ],
    'loss',
  );
  assert.equal(points.length, 10);
  assert.deepEqual(
    points.filter((p) => p.outlier).map((p) => [p.phase, p.value, p.sample]),
    [
      ['train', 9, 5],
      ['val', 1, 5],
    ],
  );
  assert.equal(
    curvePoints('a', 'run', entries.slice(1), 'loss').some((p) => p.outlier),
    false,
  );
});

test('CSV keeps raw numeric precision and safely quotes untrusted fields', () => {
  assert.equal(
    csvRow(['a,b', 'a"b', 'a\nb', '=1+1', ' @name', -0.002, undefined]),
    '"a,b","a""b","a\nb","\'=1+1","\' @name",-0.002,',
  );
});

test('a pending capacity reading excludes only the affected GPU from scheduling', () => {
  const gpu = { utilization: 0, memory_used_mb: 2048, memory_total_mb: 0 };
  const node = {
    status: 'online',
    enabled: true,
    gpu_snapshot: [{ ...gpu, vram_capacity_pending: true }, { ...gpu, memory_total_mb: 8192 }],
  };
  const stats = summarizeCluster([node]);
  assert.equal(stats.available, 1);
  assert.equal(stats.external, 0);
  assert.equal(stats.total, 2);
  // Disabling the filter clears the pending flag on the controller.
  node.gpu_snapshot[0].vram_capacity_pending = false;
  assert.equal(summarizeCluster([node]).available, 2);
});
