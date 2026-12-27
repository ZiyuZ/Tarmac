import type { Node, NodeUsagePoint } from '../../types';

export function summarizeCluster(nodes: Node[]) {
  const online = nodes.filter((node) => node.status === 'online');
  let available = 0,
    assigned = 0,
    external = 0;
  let used = 0,
    capacity = 0,
    utilization = 0,
    total = 0;

  for (const node of online) {
    for (const gpu of node.gpu_snapshot ?? []) {
      total++;
      utilization += gpu.utilization;
      if (gpu.memory_total_mb > 0) {
        used += gpu.memory_used_mb;
        capacity += gpu.memory_total_mb;
      }
      if (gpu.assigned_job_id) assigned++;
      else if (gpu.external_busy) external++;
      else if (!gpu.vram_capacity_pending && node.enabled && !node.paused && !node.gpu_probe_error && !node.disk_spaces?.some((d) => d.low)) available++;
    }
  }
  return {
    online: online.length,
    total,
    available,
    assigned,
    external,
    used,
    capacity,
    utilization: total ? utilization / total : null,
  };
}

// Keep the most recent sample per node in each window, so nodes sampled more
// frequently do not dominate the aggregate. Never carry forward offline data.
export function aggregateUsage(points: NodeUsagePoint[], hours: number) {
  const interval = hours === 1 ? 30 : hours === 6 ? 120 : 300;
  const bins = new Map<number, Map<string, NodeUsagePoint>>();
  for (const point of points) {
    const key = Math.floor(point.created_at / interval);
    let bin = bins.get(key);
    if (!bin) {
      bin = new Map();
      bins.set(key, bin);
    }
    if ((bin.get(point.node_id)?.created_at ?? -1) < point.created_at) {
      bin.set(point.node_id, point);
    }
  }

  return Array.from(bins.values(), (bin) => {
    const result: NodeUsagePoint = {
      id: 0,
      node_id: '',
      created_at: 0,
      cpu_percent: 0,
      mem_used_mb: 0,
      mem_total_mb: 0,
      gpu_util_avg: 0,
      vram_used_mb: 0,
      vram_total_mb: 0,
    };
    let gpuNodes = 0;
    for (const p of bin.values()) {
      result.created_at = Math.max(result.created_at, p.created_at);
      result.cpu_percent += p.cpu_percent;
      result.mem_used_mb += p.mem_used_mb;
      result.mem_total_mb += p.mem_total_mb;
      result.vram_used_mb += p.vram_used_mb;
      result.vram_total_mb += p.vram_total_mb;
      if (p.vram_total_mb > 0 || p.gpu_util_avg > 0) {
        gpuNodes++;
        result.gpu_util_avg += p.gpu_util_avg;
      }
    }
    result.cpu_percent /= bin.size;
    if (gpuNodes) result.gpu_util_avg /= gpuNodes;
    return result;
  }).sort((a, b) => a.created_at - b.created_at);
}
