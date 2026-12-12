import type { Job, Node } from '../../types';

export function assignedGpuLabel(job: Job, node?: Node): string | undefined {
  if (!job.assigned_node || job.assigned_node !== node?.id || !job.assigned_gpus?.length) return;
  const devices = node.gpu_snapshot;
  if (!devices || devices.length < 2) return;

  // The scheduler records UUIDs or decimal device indices. Array positions
  // and current GPU owners cannot identify a previous execution's devices.
  const byId = new Map<string, number>();
  for (const { index, uuid } of devices) {
    if (!Number.isSafeInteger(index) || index < 0) return;
    if (byId.has(String(index)) || (uuid && byId.has(uuid))) return;
    byId.set(String(index), index);
    if (uuid) byId.set(uuid, index);
  }

  const indices = job.assigned_gpus.map((id) => byId.get(id));
  if (indices.includes(undefined) || new Set(indices).size !== indices.length) return;
  return `GPU ${indices.join(', ')}`;
}
