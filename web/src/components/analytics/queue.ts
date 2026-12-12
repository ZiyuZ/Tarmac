import type { Job } from '../../types';

const temporary = new Set(['workspace', 'dependency', 'worker', 'gpu_busy', 'external', 'vram']);

// A viable candidate can wait for resources even if other nodes are offline.
export function queueWarnings(job: Job, labels: Record<string, string>): string[] {
  if (job.status !== 'queued' || !job.queue_reasons?.length) return [];
  if (job.queue_reasons.some(({ code }) => temporary.has(code))) return [];
  return job.queue_reasons.flatMap(({ code, node, detail }) => {
    if (!Object.hasOwn(labels, code)) return [];
    const candidate = node !== job.assigned_node ? node : undefined;
    const context = code === 'no_node' && detail === 'auto' ? undefined : detail;
    return [[labels[code], candidate, context].filter(Boolean).join(' · ')];
  });
}
